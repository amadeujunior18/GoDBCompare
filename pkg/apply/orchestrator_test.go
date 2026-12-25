package apply_test

import (
	"testing"

	"godbcompare/internal/fbclient"
	"godbcompare/pkg/apply"
	"godbcompare/pkg/diff"
	"godbcompare/pkg/schema"
)

const testDatabase = "D:/demoApps/go/GoDBCompare/build/testdb/apply_test.fdb"

func mustConnect(t *testing.T) *fbclient.Connection {
	t.Helper()
	conn, err := fbclient.Connect(testDatabase, "SYSDBA", "masterkey", "", "")
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { conn.Close() })
	return conn
}

// TestApplyRetriesViewsOutOfDependencyOrder is a regression test: confirmed
// running this tool against real production databases that a view can
// select from another new view in the same plan, and pkg/diff has no
// dependency ordering between views (they're independent map entries) — so
// they can be handed to Apply in either order. Without retrying failures
// across passes, whichever one happens to come first would fail outright.
func TestApplyRetriesViewsOutOfDependencyOrder(t *testing.T) {
	conn := mustConnect(t)
	dropIfExists(t, conn, "V_RETRY_DEPENDENT", "V_RETRY_BASE")

	plan := &diff.Plan{
		Changes: []diff.Change{
			// Deliberately "wrong" order: V_DEPENDENT selects from V_BASE,
			// which doesn't exist yet.
			{Kind: diff.KindViewCreateOrAlter, Name: "V_RETRY_DEPENDENT", View: &schema.View{
				Name: "V_RETRY_DEPENDENT", Source: "SELECT X FROM V_RETRY_BASE",
			}},
			{Kind: diff.KindViewCreateOrAlter, Name: "V_RETRY_BASE", View: &schema.View{
				Name: "V_RETRY_BASE", Source: "SELECT 1 AS X FROM RDB$DATABASE",
			}},
		},
	}

	result, err := apply.Apply(conn, plan, false)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if len(result.Errors) != 0 {
		t.Fatalf("expected both views to succeed via retry, got errors: %+v", result.Errors)
	}
	if len(result.Applied) != 2 {
		t.Fatalf("expected both views applied, got: %+v", result.Applied)
	}
}

// TestApplyCommitFailureDoesNotBreakConnection is a regression test: found
// running this tool against a real production database that a DDL failure
// surfacing at COMMIT time (not execute time — e.g. a PRIMARY KEY whose
// column already contains a null value) left the connection unable to
// acquire any further metadata lock for the rest of the run, because the
// failed transaction was never rolled back. Every subsequent statement
// failed with "lock conflict on no wait transaction", even after retries,
// since nothing was actually transient about it — the fix rolls back on a
// failed commit too (see executeDDLOnce in orchestrator.go).
func TestApplyCommitFailureDoesNotBreakConnection(t *testing.T) {
	conn := mustConnect(t)
	setupCommitFailureFixture(t, conn)

	plan := &diff.Plan{
		Changes: []diff.Change{
			// This PK fails at COMMIT (not execute) time: the column
			// already has a NULL value violating the new constraint.
			{Kind: diff.KindConstraintAddPK, Name: "PK_COMMIT_FAIL_TEST", TableName: "COMMIT_FAIL_TEST",
				Constraint: &schema.Constraint{Name: "PK_COMMIT_FAIL_TEST", TableName: "COMMIT_FAIL_TEST", Columns: []string{"ID"}},
			},
			// Unrelated, always-safe change right after — must still
			// succeed if the connection was left healthy.
			{Kind: diff.KindDomainCreate, Name: "DOM_COMMIT_FAIL_TEST",
				Domain: &schema.Domain{Name: "DOM_COMMIT_FAIL_TEST", FieldType: schema.FieldTypeInteger},
			},
		},
	}

	result, err := apply.Apply(conn, plan, false)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if len(result.Errors) != 1 {
		t.Fatalf("expected exactly 1 error (the PK commit failure), got: %+v", result.Errors)
	}
	found := false
	for _, c := range result.Applied {
		if c.Kind == diff.KindDomainCreate && c.Name == "DOM_COMMIT_FAIL_TEST" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected the domain create right after the failed commit to still succeed, got applied=%+v errors=%+v",
			result.Applied, result.Errors)
	}
}

func setupCommitFailureFixture(t *testing.T, conn *fbclient.Connection) {
	t.Helper()
	exec := func(sql string, mustSucceed bool) {
		tx, err := conn.Begin()
		if err != nil {
			t.Fatalf("begin: %v", err)
		}
		execErr := tx.ExecuteDDL(sql)
		if execErr != nil {
			_ = tx.Rollback()
			if mustSucceed {
				t.Fatalf("exec %q: %v", sql, execErr)
			}
			return
		}
		if err := tx.Commit(); err != nil && mustSucceed {
			t.Fatalf("commit %q: %v", sql, err)
		}
	}

	exec(`DROP DOMAIN "DOM_COMMIT_FAIL_TEST"`, false)  // best-effort, may not exist
	exec(`DROP TABLE "COMMIT_FAIL_TEST"`, false)        // best-effort, may not exist
	exec(`CREATE TABLE "COMMIT_FAIL_TEST" (ID INTEGER)`, true)
	exec(`INSERT INTO "COMMIT_FAIL_TEST" (ID) VALUES (NULL)`, true)
}

// dropIfExists best-effort drops each view so this test can rerun against a
// database left over from a previous run (views are now created with a
// plain CREATE VIEW when ExistsOnTarget isn't set — see view.go).
func dropIfExists(t *testing.T, conn *fbclient.Connection, viewNames ...string) {
	t.Helper()
	for _, name := range viewNames {
		tx, err := conn.Begin()
		if err != nil {
			t.Fatalf("begin: %v", err)
		}
		_ = tx.ExecuteDDL(`DROP VIEW "` + name + `"`)
		_ = tx.Commit()
	}
}
