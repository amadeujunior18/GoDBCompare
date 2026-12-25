package ddl_test

import (
	"strings"
	"testing"

	"godbcompare/pkg/ddl"
	"godbcompare/pkg/diff"
	"godbcompare/pkg/schema"
)

func TestUDFCreateAndDropDDL(t *testing.T) {
	// Mirrors the real LTRIM UDF inspected in C:\Atualiza\DADOS.GDB.
	c := diff.Change{
		Kind: diff.KindUDFCreate,
		Name: "LTRIM",
		UDF: &schema.UDF{
			Name:           "LTRIM",
			ModuleName:     "ib_udf",
			EntryPoint:     "IB_UDF_ltrim",
			ReturnArgument: 0,
			Arguments: []schema.UDFArgument{
				{Position: 0, Mechanism: -1, FieldType: schema.FieldTypeCString, Length: 80, CharSetID: 21},
				{Position: 1, Mechanism: 1, FieldType: schema.FieldTypeCString, Length: 80, CharSetID: 21},
			},
		},
	}
	got := generate(t, c)
	want := "DECLARE EXTERNAL FUNCTION \"LTRIM\"\n" +
		"  CSTRING(80) CHARACTER SET ISO8859_1\n" +
		"RETURNS CSTRING(80) CHARACTER SET ISO8859_1 FREE_IT\n" +
		"ENTRY_POINT 'IB_UDF_ltrim' MODULE_NAME 'ib_udf';"
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}

	drop := generate(t, diff.Change{Kind: diff.KindUDFDrop, Name: "LTRIM"})
	if drop != `DROP EXTERNAL FUNCTION "LTRIM";` {
		t.Errorf("drop got %q", drop)
	}
}

func TestExceptionAndRoleDDL(t *testing.T) {
	exc := generate(t, diff.Change{
		Kind:      diff.KindExceptionCreateOrAlter,
		Name:      "E_SALDO",
		Exception: &schema.Exception{Name: "E_SALDO", Message: "Saldo d'agua insuficiente"},
	})
	if exc != `CREATE OR ALTER EXCEPTION "E_SALDO" 'Saldo d''agua insuficiente';` {
		t.Errorf("exception got %q", exc)
	}
	if got := generate(t, diff.Change{Kind: diff.KindExceptionDrop, Name: "E_SALDO"}); got != `DROP EXCEPTION "E_SALDO";` {
		t.Errorf("exception drop got %q", got)
	}

	role := generate(t, diff.Change{
		Kind: diff.KindRoleCreate,
		Name: "FINANCEIRO",
		Role: &schema.Role{Name: "FINANCEIRO"},
	})
	if role != `CREATE ROLE "FINANCEIRO";` {
		t.Errorf("role got %q", role)
	}
	if got := generate(t, diff.Change{Kind: diff.KindRoleDrop, Name: "FINANCEIRO"}); got != `DROP ROLE "FINANCEIRO";` {
		t.Errorf("role drop got %q", got)
	}
}

func TestCollationPlacedAfterNotNullPerFirebirdBNF(t *testing.T) {
	col := diff.Change{
		Kind:      diff.KindColumnAdd,
		TableName: "CLIENTE",
		Column: &schema.Column{
			Name:          "NOME",
			FieldType:     schema.FieldTypeVarchar,
			CharLength:    60,
			CharSetID:     53,
			CollationID:   6,
			CollationName: "WIN_PTBR",
			DefaultSource: "DEFAULT ''",
			NotNull:       true,
		},
	}
	got := generate(t, col)
	want := `ALTER TABLE "CLIENTE" ADD "NOME" VARCHAR(60) CHARACTER SET WIN1252 DEFAULT '' NOT NULL COLLATE WIN_PTBR;`
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}

	dom := diff.Change{
		Kind: diff.KindDomainCreate,
		Domain: &schema.Domain{
			Name:             "DOM_NOME",
			FieldType:        schema.FieldTypeVarchar,
			CharLength:       60,
			CharSetID:        53,
			CollationID:      6,
			DefaultSource:    "DEFAULT ''",
			NotNull:          true,
			ValidationSource: "CHECK (VALUE <> '')",
		},
	}
	gotDom := generate(t, dom)
	wantDom := `CREATE DOMAIN "DOM_NOME" AS VARCHAR(60) CHARACTER SET WIN1252 DEFAULT '' NOT NULL CHECK (VALUE <> '') COLLATE WIN_PTBR;`
	if gotDom != wantDom {
		t.Errorf("domain got:\n%s\nwant:\n%s", gotDom, wantDom)
	}
}

func TestNullClearingAndComputedAlterDDL(t *testing.T) {
	if got := generate(t, diff.Change{Kind: diff.KindTableDescriptionUpdate, TableName: "T", Description: ""}); got !=
		`UPDATE RDB$RELATIONS SET RDB$DESCRIPTION = NULL WHERE RDB$RELATION_NAME = 'T';` {
		t.Errorf("table desc clear got %q", got)
	}
	if got := generate(t, diff.Change{Kind: diff.KindColumnDefaultUpdate, TableName: "T", Name: "C", Column: &schema.Column{Name: "C"}}); got !=
		`UPDATE RDB$RELATION_FIELDS SET RDB$DEFAULT_SOURCE = NULL WHERE RDB$RELATION_NAME = 'T' AND RDB$FIELD_NAME = 'C';` {
		t.Errorf("col default clear got %q", got)
	}
	if got := generate(t, diff.Change{Kind: diff.KindColumnComputedAlter, TableName: "T", Name: "TOTAL", Column: &schema.Column{Name: "TOTAL", ComputedSource: "(A + B)"}}); got !=
		`ALTER TABLE "T" ALTER COLUMN "TOTAL" COMPUTED BY (A + B);` {
		t.Errorf("computed alter got %q", got)
	}
}

func TestGrantToProcedureAndRevokeDDL(t *testing.T) {
	g := &schema.Grant{
		Privilege:       "UPDATE",
		ObjectName:      "ESTOQUE",
		ObjectType:      schema.ObjTypeRelation,
		FieldName:       "SALDO",
		UserOrRole:      "SP_BAIXA",
		UserType:        schema.ObjTypeProcedure,
		WithGrantOption: true,
	}
	if got := generate(t, diff.Change{Kind: diff.KindGrantAdd, Grant: g}); got !=
		`GRANT UPDATE ("SALDO") ON "ESTOQUE" TO PROCEDURE "SP_BAIXA" WITH GRANT OPTION;` {
		t.Errorf("grant add got %q", got)
	}
	if got := generate(t, diff.Change{Kind: diff.KindGrantRevoke, Grant: g}); got !=
		`REVOKE UPDATE ("SALDO") ON "ESTOQUE" FROM PROCEDURE "SP_BAIXA";` {
		t.Errorf("grant revoke got %q", got)
	}
}

func TestFormatScriptUsesSetTermAroundProcedures(t *testing.T) {
	plan := &diff.Plan{
		Changes: []diff.Change{
			{Kind: diff.KindGeneratorCreate, Name: "GEN_1", Generator: &schema.Generator{Name: "GEN_1"}},
			{Kind: diff.KindProcedureCreateOrAlter, Name: "SP_1", Procedure: &schema.Procedure{
				Name: "SP_1", Source: "BEGIN\n  EXIT;\nEND",
			}},
		},
		Warnings: []diff.Warning{{TableName: "T", ObjectName: "C", Reason: "manual review"}},
	}
	script, err := ddl.FormatScript(plan)
	if err != nil {
		t.Fatalf("FormatScript: %v", err)
	}
	if !strings.Contains(script, "SET TERM ^ ;") || !strings.Contains(script, "END^\nSET TERM ; ^") {
		t.Errorf("expected SET TERM wrapper around procedure in script:\n%s", script)
	}
	if !strings.Contains(script, "-- WARNING [T.C]: manual review") {
		t.Errorf("expected warning comment in script:\n%s", script)
	}
}
