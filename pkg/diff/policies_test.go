package diff_test

import (
	"reflect"
	"testing"

	"godbcompare/pkg/diff"
	"godbcompare/pkg/schema"
)

func TestDiffDeterminismAcrossRuns(t *testing.T) {
	master := schema.NewSchema()
	for _, name := range []string{"Z_TAB", "A_TAB", "M_TAB", "B_TAB"} {
		master.Tables[name] = &schema.Table{
			Name:        name,
			Columns:     map[string]*schema.Column{"ID": {Name: "ID", FieldType: schema.FieldTypeInteger}},
			ColumnOrder: []string{"ID"},
		}
	}
	master.UDFs["SUBSTR"] = &schema.UDF{Name: "SUBSTR", ModuleName: "ib_udf", EntryPoint: "IB_UDF_substr"}
	master.Exceptions["E_SALDO"] = &schema.Exception{Name: "E_SALDO", Message: "Saldo insuficiente"}
	master.Roles["ROLE_CAIXA"] = &schema.Role{Name: "ROLE_CAIXA"}

	target := schema.NewSchema()
	for _, name := range []string{"ORPHAN_Z", "ORPHAN_A", "ORPHAN_M"} {
		target.Tables[name] = &schema.Table{Name: name, Columns: map[string]*schema.Column{}}
	}

	baseline := diff.Diff(master, target)
	for i := 0; i < 30; i++ {
		got := diff.Diff(master, target)
		if !reflect.DeepEqual(baseline.Changes, got.Changes) {
			t.Fatalf("iteration %d produced non-deterministic Plan.Changes:\nwant=%+v\ngot =%+v",
				i, baseline.Changes, got.Changes)
		}
	}
}

func TestDiffDropPoliciesMirrorVsSafeVsAdditive(t *testing.T) {
	master := schema.NewSchema()
	target := schema.NewSchema()
	target.Tables["EMPTY_ORPHAN"] = &schema.Table{Name: "EMPTY_ORPHAN", IsEmpty: true, Columns: map[string]*schema.Column{}}
	target.Tables["DATA_ORPHAN"] = &schema.Table{Name: "DATA_ORPHAN", IsEmpty: false, Columns: map[string]*schema.Column{}}
	target.Procedures["ORPHAN_PROC"] = &schema.Procedure{Name: "ORPHAN_PROC", Source: "BEGIN END"}
	target.Views["ORPHAN_VIEW"] = &schema.View{Name: "ORPHAN_VIEW", Source: "SELECT 1 FROM RDB$DATABASE"}

	// 1. MirrorMaster drops everything.
	pMirror := diff.DiffWithOptions(master, target, diff.Options{DropPolicy: diff.DropPolicyMirrorMaster})
	if _, ok := findChange(pMirror, diff.KindTableDrop, "DATA_ORPHAN"); !ok {
		t.Errorf("MirrorMaster: expected DATA_ORPHAN to be dropped")
	}
	if _, ok := findChange(pMirror, diff.KindTableDrop, "EMPTY_ORPHAN"); !ok {
		t.Errorf("MirrorMaster: expected EMPTY_ORPHAN to be dropped")
	}
	if _, ok := findChange(pMirror, diff.KindViewDrop, "ORPHAN_VIEW"); !ok {
		t.Errorf("MirrorMaster: expected ORPHAN_VIEW to be dropped")
	}

	// 2. MirrorSafe drops EMPTY_ORPHAN and ORPHAN_VIEW/PROC, but warns on DATA_ORPHAN.
	pSafe := diff.DiffWithOptions(master, target, diff.Options{DropPolicy: diff.DropPolicyMirrorSafe})
	if _, ok := findChange(pSafe, diff.KindTableDrop, "EMPTY_ORPHAN"); !ok {
		t.Errorf("MirrorSafe: expected EMPTY_ORPHAN to be dropped")
	}
	if _, ok := findChange(pSafe, diff.KindTableDrop, "DATA_ORPHAN"); ok {
		t.Errorf("MirrorSafe: must NOT drop non-empty table DATA_ORPHAN")
	}
	if len(pSafe.Warnings) != 1 || pSafe.Warnings[0].TableName != "DATA_ORPHAN" {
		t.Errorf("MirrorSafe: expected warning on DATA_ORPHAN, got %+v", pSafe.Warnings)
	}
	if _, ok := findChange(pSafe, diff.KindProcedureDrop, "ORPHAN_PROC"); !ok {
		t.Errorf("MirrorSafe: expected stateless ORPHAN_PROC to be dropped")
	}

	// 3. AdditiveOnly drops nothing.
	pAdd := diff.DiffWithOptions(master, target, diff.Options{DropPolicy: diff.DropPolicyAdditiveOnly})
	if len(pAdd.Changes) != 0 {
		t.Errorf("AdditiveOnly: expected 0 drops, got %+v", pAdd.Changes)
	}
}

func TestDiffCharToVarcharWidenIsSafe(t *testing.T) {
	// Real case: PACIENTE.PAC_SEXO CHAR(1) -> VARCHAR(100).
	master := schema.NewSchema()
	master.Tables["PACIENTE"] = &schema.Table{
		Name: "PACIENTE",
		Columns: map[string]*schema.Column{
			"PAC_SEXO": {Name: "PAC_SEXO", FieldType: schema.FieldTypeVarchar, Length: 100, CharLength: 100},
		},
		ColumnOrder: []string{"PAC_SEXO"},
	}
	target := schema.NewSchema()
	target.Tables["PACIENTE"] = &schema.Table{
		Name: "PACIENTE",
		Columns: map[string]*schema.Column{
			"PAC_SEXO": {Name: "PAC_SEXO", FieldType: schema.FieldTypeChar, Length: 1, CharLength: 1},
		},
		ColumnOrder: []string{"PAC_SEXO"},
		IsEmpty:     false,
	}

	p := diff.Diff(master, target)
	if _, ok := findChange(p, diff.KindColumnAlter, "PAC_SEXO"); !ok {
		t.Fatalf("expected CHAR(1) -> VARCHAR(100) safe widen, got changes=%+v warnings=%+v", p.Changes, p.Warnings)
	}
	if len(p.Warnings) != 0 {
		t.Errorf("expected 0 warnings, got %+v", p.Warnings)
	}
}

func TestDiffNullToNotNullBlockedWhenHasNulls(t *testing.T) {
	master := schema.NewSchema()
	master.Tables["VEICULO"] = &schema.Table{
		Name: "VEICULO",
		Columns: map[string]*schema.Column{
			"VEI_ID": {Name: "VEI_ID", FieldType: schema.FieldTypeInteger, NotNull: true},
		},
		ColumnOrder: []string{"VEI_ID"},
	}
	master.Constraints["PK_VEICULO"] = &schema.Constraint{
		Name: "PK_VEICULO", TableName: "VEICULO", Type: "PRIMARY KEY", Columns: []string{"VEI_ID"},
	}

	target := schema.NewSchema()
	target.Tables["VEICULO"] = &schema.Table{
		Name: "VEICULO",
		Columns: map[string]*schema.Column{
			"VEI_ID": {Name: "VEI_ID", FieldType: schema.FieldTypeInteger, NotNull: false, HasNulls: true},
		},
		ColumnOrder: []string{"VEI_ID"},
		IsEmpty:     false,
	}

	p := diff.Diff(master, target)
	if _, ok := findChange(p, diff.KindColumnNullFlagSet, "VEI_ID"); ok {
		t.Fatalf("must not emit KindColumnNullFlagSet when HasNulls=true")
	}
	if _, ok := findChange(p, diff.KindConstraintAddPK, "PK_VEICULO"); ok {
		t.Fatalf("must not emit PK creation when column cannot become NOT NULL")
	}
	if len(p.Warnings) != 2 {
		t.Fatalf("expected 2 warnings (column null + PK blocked), got %+v", p.Warnings)
	}
}

func TestDiffComputedColumnExpressionAlter(t *testing.T) {
	master := schema.NewSchema()
	master.Tables["ITENS"] = &schema.Table{
		Name: "ITENS",
		Columns: map[string]*schema.Column{
			"TOTAL": {Name: "TOTAL", ComputedSource: "(QTD * PRECO - DESCONTO)"},
		},
		ColumnOrder: []string{"TOTAL"},
	}
	target := schema.NewSchema()
	target.Tables["ITENS"] = &schema.Table{
		Name: "ITENS",
		Columns: map[string]*schema.Column{
			"TOTAL": {Name: "TOTAL", ComputedSource: "(QTD * PRECO)"},
		},
		ColumnOrder: []string{"TOTAL"},
	}

	p := diff.Diff(master, target)
	if _, ok := findChange(p, diff.KindColumnComputedAlter, "TOTAL"); !ok {
		t.Fatalf("expected KindColumnComputedAlter, got %+v", p.Changes)
	}
}

func TestDiffClearsRemovedDefaultAndDescriptions(t *testing.T) {
	master := schema.NewSchema()
	master.Tables["T"] = &schema.Table{
		Name:        "T",
		Description: "", // removed on master
		Columns: map[string]*schema.Column{
			"C": {Name: "C", FieldType: schema.FieldTypeInteger, DefaultSource: "", Description: ""},
		},
		ColumnOrder: []string{"C"},
	}
	target := schema.NewSchema()
	target.Tables["T"] = &schema.Table{
		Name:        "T",
		Description: "old table desc",
		Columns: map[string]*schema.Column{
			"C": {Name: "C", FieldType: schema.FieldTypeInteger, DefaultSource: "DEFAULT 0", Description: "old col desc"},
		},
		ColumnOrder: []string{"C"},
	}

	p := diff.Diff(master, target)
	if _, ok := findChange(p, diff.KindTableDescriptionUpdate, "T"); !ok {
		t.Errorf("expected table description clear change")
	}
	if _, ok := findChange(p, diff.KindColumnDescriptionUpdate, "C"); !ok {
		t.Errorf("expected column description clear change")
	}
	if _, ok := findChange(p, diff.KindColumnDefaultUpdate, "C"); !ok {
		t.Errorf("expected column default clear change")
	}
}

func TestDiffFKDropOrderedBeforeOrphanedTableDrop(t *testing.T) {
	// KEPT_CHILD on target still has an FK pointing to ORPHAN_PARENT.
	// The FK must be dropped BEFORE DROP TABLE "ORPHAN_PARENT".
	master := schema.NewSchema()
	master.Tables["KEPT_CHILD"] = &schema.Table{
		Name:        "KEPT_CHILD",
		Columns:     map[string]*schema.Column{"PARENT_ID": {Name: "PARENT_ID", FieldType: schema.FieldTypeInteger}},
		ColumnOrder: []string{"PARENT_ID"},
	}

	target := schema.NewSchema()
	target.Tables["KEPT_CHILD"] = &schema.Table{
		Name:        "KEPT_CHILD",
		Columns:     map[string]*schema.Column{"PARENT_ID": {Name: "PARENT_ID", FieldType: schema.FieldTypeInteger}},
		ColumnOrder: []string{"PARENT_ID"},
	}
	target.Tables["ORPHAN_PARENT"] = &schema.Table{
		Name:        "ORPHAN_PARENT",
		Columns:     map[string]*schema.Column{"ID": {Name: "ID", FieldType: schema.FieldTypeInteger, NotNull: true}},
		ColumnOrder: []string{"ID"},
	}
	target.Constraints["FK_KEPT_TO_ORPHAN"] = &schema.Constraint{
		Name: "FK_KEPT_TO_ORPHAN", TableName: "KEPT_CHILD", Type: "FOREIGN KEY",
		Columns: []string{"PARENT_ID"}, RefTableName: "ORPHAN_PARENT", RefColumns: []string{"ID"},
	}

	p := diff.Diff(master, target)
	fkDropIdx := findChangeIndex(p, diff.KindConstraintDrop, "FK_KEPT_TO_ORPHAN")
	tblDropIdx := findChangeIndex(p, diff.KindTableDrop, "ORPHAN_PARENT")
	if fkDropIdx < 0 || tblDropIdx < 0 {
		t.Fatalf("expected both FK drop and table drop, got %+v", p.Changes)
	}
	if fkDropIdx >= tblDropIdx {
		t.Fatalf("FK drop (%d) must execute before orphan table drop (%d)", fkDropIdx, tblDropIdx)
	}
}
