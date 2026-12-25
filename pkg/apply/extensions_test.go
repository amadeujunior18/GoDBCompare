package apply_test

import (
	"context"
	"testing"

	"godbcompare/internal/fbclient"
	"godbcompare/pkg/apply"
	"godbcompare/pkg/diff"
	"godbcompare/pkg/schema"
)

func execBestEffort(conn *fbclient.Connection, sqls ...string) {
	for _, sql := range sqls {
		tx, err := conn.Begin()
		if err != nil {
			continue
		}
		if err := tx.ExecuteDDL(sql); err != nil {
			_ = tx.Rollback()
			continue
		}
		if err := tx.Commit(); err != nil {
			_ = tx.Rollback()
		}
	}
}

func TestApplyMutuallyRecursiveProceduresSucceedViaStubs(t *testing.T) {
	conn := mustConnect(t)
	execBestEffort(conn,
		`CREATE OR ALTER PROCEDURE "SP_MUTUAL_A" AS BEGIN EXIT; END`,
		`CREATE OR ALTER PROCEDURE "SP_MUTUAL_B" AS BEGIN EXIT; END`,
		`DROP PROCEDURE "SP_MUTUAL_A"`,
		`DROP PROCEDURE "SP_MUTUAL_B"`,
	)

	plan := &diff.Plan{
		Changes: []diff.Change{
			{
				Kind: diff.KindProcedureCreateOrAlter,
				Name: "SP_MUTUAL_A",
				Procedure: &schema.Procedure{
					Name:        "SP_MUTUAL_A",
					InputParams: []schema.Parameter{{Name: "N", FieldType: schema.FieldTypeInteger}},
					Source:      "BEGIN\n  IF (N > 0) THEN EXECUTE PROCEDURE \"SP_MUTUAL_B\" (N - 1);\nEND",
				},
			},
			{
				Kind: diff.KindProcedureCreateOrAlter,
				Name: "SP_MUTUAL_B",
				Procedure: &schema.Procedure{
					Name:        "SP_MUTUAL_B",
					InputParams: []schema.Parameter{{Name: "N", FieldType: schema.FieldTypeInteger}},
					Source:      "BEGIN\n  IF (N > 0) THEN EXECUTE PROCEDURE \"SP_MUTUAL_A\" (N - 1);\nEND",
				},
			},
		},
	}

	var events []apply.ProgressEvent
	res, err := apply.ApplyWithContext(context.Background(), conn, plan, apply.ApplyOptions{
		OnProgress: func(ev apply.ProgressEvent) {
			events = append(events, ev)
		},
	})
	if err != nil {
		t.Fatalf("ApplyWithContext: %v", err)
	}
	if len(res.Errors) != 0 {
		t.Fatalf("expected 0 errors via stub resolution, got: %+v", res.Errors)
	}
	if len(res.Applied) != 2 || len(events) != 2 {
		t.Fatalf("expected 2 applied changes and 2 progress events, got applied=%d events=%d", len(res.Applied), len(events))
	}
}

func TestApplyOrphanProcedureDropsRetryInDependencyOrder(t *testing.T) {
	conn := mustConnect(t)
	execBestEffort(conn,
		`CREATE OR ALTER PROCEDURE "SP_ORPH_CALLEE" AS BEGIN EXIT; END`,
		`CREATE OR ALTER PROCEDURE "SP_ORPH_CALLER" AS BEGIN EXECUTE PROCEDURE "SP_ORPH_CALLEE"; END`,
	)

	// Deliberately place callee BEFORE caller so the first DROP attempt is
	// blocked by Firebird's dependency check and must succeed on pass 2.
	plan := &diff.Plan{
		Changes: []diff.Change{
			{Kind: diff.KindProcedureDrop, Name: "SP_ORPH_CALLEE"},
			{Kind: diff.KindProcedureDrop, Name: "SP_ORPH_CALLER"},
		},
	}

	res, err := apply.Apply(conn, plan, false)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if len(res.Errors) != 0 {
		t.Fatalf("expected orphan drops to converge via retry, got errors: %+v", res.Errors)
	}
	if len(res.Applied) != 2 {
		t.Fatalf("expected 2 applied drops, got %+v", res.Applied)
	}
}

func TestApplyGuardrailRefusesNullFlagSetWhenColumnHasNulls(t *testing.T) {
	conn := mustConnect(t)
	execBestEffort(conn, `DROP TABLE "NULL_GUARD_TEST"`)
	execBestEffort(conn,
		`CREATE TABLE "NULL_GUARD_TEST" ("VAL" INTEGER)`,
		`INSERT INTO "NULL_GUARD_TEST" ("VAL") VALUES (NULL)`,
	)

	plan := &diff.Plan{
		Changes: []diff.Change{
			{Kind: diff.KindColumnNullFlagSet, TableName: "NULL_GUARD_TEST", Name: "VAL"},
		},
	}

	res, err := apply.Apply(conn, plan, false)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if len(res.Errors) != 1 {
		t.Fatalf("expected 1 guardrail error refusing RDB$NULL_FLAG=1 on NULL data, got applied=%+v errors=%+v",
			res.Applied, res.Errors)
	}

	// Verify RDB$NULL_FLAG was NOT set in the system catalog.
	s, err := schema.Read(conn)
	if err != nil {
		t.Fatalf("schema.Read: %v", err)
	}
	if s.Tables["NULL_GUARD_TEST"].Columns["VAL"].NotNull {
		t.Fatalf("RDB$NULL_FLAG must remain unset when column has NULL rows")
	}
}
