package godbcompare_test

import (
	"context"
	"testing"

	"godbcompare/internal/fbclient"
	"godbcompare/pkg/godbcompare"
	"godbcompare/pkg/schema"
)

func connectFor(t *testing.T, db string) (*fbclient.Connection, error) {
	t.Helper()
	return fbclient.Connect(db, "SYSDBA", "masterkey", "", "")
}

const (
	masterDB = "D:/demoApps/go/GoDBCompare/build/testdb/master.fdb"
	targetDB = "D:/demoApps/go/GoDBCompare/build/testdb/target.fdb"
)

func connOpts(db string) godbcompare.ConnectOptions {
	return godbcompare.ConnectOptions{Database: db, User: "SYSDBA", Password: "masterkey"}
}

func TestSyncEndToEnd(t *testing.T) {
	ctx := context.Background()

	result, err := godbcompare.Sync(ctx, connOpts(masterDB), connOpts(targetDB), godbcompare.CompareOptions{})
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if len(result.Errors) != 0 {
		t.Fatalf("expected no errors applying the plan, got: %+v", result.Errors)
	}
	t.Logf("first Sync: %s (warnings=%+v)", result.Summary(), result.Skipped)

	// Row-count safety check is on by default: every target table should
	// have been counted before and after, and nothing should have dropped
	// (this tool never issues DROP/DELETE).
	if result.BeforeRowCounts == nil || result.AfterRowCounts == nil {
		t.Errorf("expected BeforeRowCounts/AfterRowCounts to be populated by default, got before=%v after=%v",
			result.BeforeRowCounts, result.AfterRowCounts)
	}
	if len(result.RowCountDrops) != 0 {
		t.Errorf("expected no row-count drops, got: %+v", result.RowCountDrops)
	}
	if n, ok := result.BeforeRowCounts["LEGACY_DATA"]; !ok || n != 1 {
		t.Errorf("expected LEGACY_DATA to have had 1 row before Sync, got %d (ok=%v)", n, ok)
	}

	// Re-read target and confirm it now has everything master has additively.
	targetConn, err := connectFor(t, targetDB)
	if err != nil {
		t.Fatalf("connect target: %v", err)
	}
	defer targetConn.Close()

	targetSchema, err := schema.Read(targetConn)
	if err != nil {
		t.Fatalf("read target schema: %v", err)
	}

	for _, name := range []string{"CUSTOMERS", "ORDERS"} {
		if _, ok := targetSchema.Tables[name]; !ok {
			t.Errorf("expected table %s to exist on target after Sync", name)
		}
	}
	if _, ok := targetSchema.Tables["CUSTOMERS"].Columns["BALANCE"]; !ok {
		t.Errorf("expected CUSTOMERS.BALANCE to exist on target after Sync")
	}
	if _, ok := targetSchema.Tables["CUSTOMERS"].Columns["EMAIL"]; !ok {
		t.Errorf("expected CUSTOMERS.EMAIL to exist on target after Sync")
	}
	if _, ok := targetSchema.Generators["GEN_CUSTOMERS_ID"]; !ok {
		t.Errorf("expected generator GEN_CUSTOMERS_ID to exist on target after Sync")
	}
	if _, ok := targetSchema.Constraints["FK_ORDERS_CUSTOMER"]; !ok {
		t.Errorf("expected FK_ORDERS_CUSTOMER to exist on target after Sync")
	}
	if _, ok := targetSchema.Constraints["CHK_ORDERS_AMOUNT"]; !ok {
		t.Errorf("expected CHK_ORDERS_AMOUNT to exist on target after Sync")
	}
	if _, ok := targetSchema.Indexes["IDX_ORDERS_AMOUNT"]; !ok {
		t.Errorf("expected IDX_ORDERS_AMOUNT to exist on target after Sync")
	}
	if _, ok := targetSchema.Triggers["TRG_CUSTOMERS_BI"]; !ok {
		t.Errorf("expected TRG_CUSTOMERS_BI to exist on target after Sync")
	}
	if _, ok := targetSchema.Views["V_CUSTOMER_ORDERS"]; !ok {
		t.Errorf("expected V_CUSTOMER_ORDERS to exist on target after Sync")
	}
	if _, ok := targetSchema.Procedures["GET_CUSTOMER_BALANCE"]; !ok {
		t.Errorf("expected procedure GET_CUSTOMER_BALANCE to exist on target after Sync")
	}

	// NAME is a genuine safe widen (master VARCHAR(60) vs target
	// VARCHAR(40)): target should end up matching master.
	if targetSchema.Tables["CUSTOMERS"].Columns["NAME"].CharLength != 60 {
		t.Errorf("expected CUSTOMERS.NAME to be widened to VARCHAR(60), got length=%d",
			targetSchema.Tables["CUSTOMERS"].Columns["NAME"].CharLength)
	}

	// STATUS is a cross-category type conflict (master INTEGER vs target
	// VARCHAR(10)) — Firebird rejects ALTER COLUMN TYPE across character/
	// numeric categories outright, even on an empty table, so this must
	// stay a warning and the column must remain untouched.
	if targetSchema.Tables["CUSTOMERS"].Columns["STATUS"].FieldType != schema.FieldTypeVarchar {
		t.Errorf("expected CUSTOMERS.STATUS to remain VARCHAR on target (cross-category change must not be applied), got fieldtype=%d",
			targetSchema.Tables["CUSTOMERS"].Columns["STATUS"].FieldType)
	}
	foundStatusWarning := false
	for _, w := range result.Skipped {
		if w.ObjectName == "STATUS" {
			foundStatusWarning = true
		}
	}
	if !foundStatusWarning {
		t.Errorf("expected a warning about CUSTOMERS.STATUS, got: %+v", result.Skipped)
	}

	// SCORE is a same-category conflict (NUMERIC vs DECIMAL subtype), and
	// CUSTOMERS has zero rows on target — no data at risk, so it should be
	// auto-corrected to match master instead of only warned about.
	if targetSchema.Tables["CUSTOMERS"].Columns["SCORE"].SubType != 1 {
		t.Errorf("expected CUSTOMERS.SCORE to be retyped to NUMERIC (subtype 1) (empty table, safe to fix), got subtype=%d",
			targetSchema.Tables["CUSTOMERS"].Columns["SCORE"].SubType)
	}

	// LEGACY_DATA.CODE is the same kind of type conflict (master INTEGER vs
	// target VARCHAR(10)), but target's LEGACY_DATA already has a row —
	// must stay a warning, and the column must remain untouched.
	if targetSchema.Tables["LEGACY_DATA"].Columns["CODE"].FieldType != schema.FieldTypeVarchar {
		t.Errorf("expected LEGACY_DATA.CODE to remain VARCHAR on target (table is not empty, unsafe change must not be applied), got fieldtype=%d",
			targetSchema.Tables["LEGACY_DATA"].Columns["CODE"].FieldType)
	}
	foundLegacyWarning := false
	for _, w := range result.Skipped {
		if w.ObjectName == "CODE" {
			foundLegacyWarning = true
		}
	}
	if !foundLegacyWarning {
		t.Errorf("expected a warning about LEGACY_DATA.CODE, got: %+v", result.Skipped)
	}

	// Second run should be idempotent: nothing left to apply.
	result2, err := godbcompare.Sync(ctx, connOpts(masterDB), connOpts(targetDB), godbcompare.CompareOptions{})
	if err != nil {
		t.Fatalf("second Sync: %v", err)
	}
	if len(result2.Applied) != 0 {
		t.Errorf("expected second Sync to be a no-op, but it applied: %+v", result2.Applied)
	}
	if len(result2.Errors) != 0 {
		t.Errorf("expected no errors on second Sync, got: %+v", result2.Errors)
	}

	// SkipRowCountCheck=true must skip the check entirely (no maps populated).
	result3, err := godbcompare.Sync(ctx, connOpts(masterDB), connOpts(targetDB), godbcompare.CompareOptions{SkipRowCountCheck: true})
	if err != nil {
		t.Fatalf("third Sync (SkipRowCountCheck): %v", err)
	}
	if result3.BeforeRowCounts != nil || result3.AfterRowCounts != nil || result3.RowCountDrops != nil {
		t.Errorf("expected row-count check to be skipped, got before=%v after=%v drops=%v",
			result3.BeforeRowCounts, result3.AfterRowCounts, result3.RowCountDrops)
	}
}
