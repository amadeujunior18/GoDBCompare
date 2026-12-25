package diff_test

import (
	"testing"

	"godbcompare/pkg/diff"
	"godbcompare/pkg/schema"
)

func emptySchema() *schema.Schema {
	return &schema.Schema{
		Tables:      map[string]*schema.Table{},
		Domains:     map[string]*schema.Domain{},
		Generators:  map[string]*schema.Generator{},
		Indexes:     map[string]*schema.Index{},
		Constraints: map[string]*schema.Constraint{},
		Triggers:    map[string]*schema.Trigger{},
		Procedures:  map[string]*schema.Procedure{},
		Views:       map[string]*schema.View{},
	}
}

func findChange(p *diff.Plan, kind diff.ChangeKind, name string) (diff.Change, bool) {
	for _, c := range p.Changes {
		if c.Kind == kind && c.Name == name {
			return c, true
		}
	}
	return diff.Change{}, false
}

func findChangeIndex(p *diff.Plan, kind diff.ChangeKind, name string) int {
	for i, c := range p.Changes {
		if c.Kind == kind && c.Name == name {
			return i
		}
	}
	return -1
}

func TestDiffNewTable(t *testing.T) {
	master := emptySchema()
	master.Tables["CUSTOMERS"] = &schema.Table{
		Name:        "CUSTOMERS",
		Columns:     map[string]*schema.Column{"ID": {Name: "ID", FieldType: schema.FieldTypeInteger, NotNull: true}},
		ColumnOrder: []string{"ID"},
	}
	target := emptySchema()

	p := diff.Diff(master, target)

	if _, ok := findChange(p, diff.KindTableCreate, "CUSTOMERS"); !ok {
		t.Fatalf("expected a table_create change for CUSTOMERS, got: %+v", p.Changes)
	}
	if len(p.Warnings) != 0 {
		t.Errorf("expected no warnings, got: %+v", p.Warnings)
	}
}

func TestDiffNewColumnOnExistingTable(t *testing.T) {
	master := emptySchema()
	master.Tables["CUSTOMERS"] = &schema.Table{
		Name: "CUSTOMERS",
		Columns: map[string]*schema.Column{
			"ID":   {Name: "ID", FieldType: schema.FieldTypeInteger, NotNull: true},
			"NAME": {Name: "NAME", FieldType: schema.FieldTypeVarchar, Length: 60},
		},
		ColumnOrder: []string{"ID", "NAME"},
	}
	target := emptySchema()
	target.Tables["CUSTOMERS"] = &schema.Table{
		Name:        "CUSTOMERS",
		Columns:     map[string]*schema.Column{"ID": {Name: "ID", FieldType: schema.FieldTypeInteger, NotNull: true}},
		ColumnOrder: []string{"ID"},
	}

	p := diff.Diff(master, target)

	c, ok := findChange(p, diff.KindColumnAdd, "NAME")
	if !ok {
		t.Fatalf("expected a column_add change for NAME, got: %+v", p.Changes)
	}
	if c.TableName != "CUSTOMERS" {
		t.Errorf("expected TableName=CUSTOMERS, got %q", c.TableName)
	}
}

func TestDiffSafeColumnWiden(t *testing.T) {
	master := emptySchema()
	master.Tables["CUSTOMERS"] = &schema.Table{
		Name: "CUSTOMERS",
		Columns: map[string]*schema.Column{
			"NAME": {Name: "NAME", FieldType: schema.FieldTypeVarchar, Length: 120},
		},
		ColumnOrder: []string{"NAME"},
	}
	target := emptySchema()
	target.Tables["CUSTOMERS"] = &schema.Table{
		Name: "CUSTOMERS",
		Columns: map[string]*schema.Column{
			"NAME": {Name: "NAME", FieldType: schema.FieldTypeVarchar, Length: 60},
		},
		ColumnOrder: []string{"NAME"},
	}

	p := diff.Diff(master, target)

	if _, ok := findChange(p, diff.KindColumnAlter, "NAME"); !ok {
		t.Fatalf("expected a column_alter (safe widen) change for NAME, got changes=%+v warnings=%+v", p.Changes, p.Warnings)
	}
	if len(p.Warnings) != 0 {
		t.Errorf("expected no warnings for a safe widen, got: %+v", p.Warnings)
	}
}

func TestDiffUnsafeColumnChangeIsWarningOnly(t *testing.T) {
	master := emptySchema()
	master.Tables["CUSTOMERS"] = &schema.Table{
		Name: "CUSTOMERS",
		Columns: map[string]*schema.Column{
			"NAME": {Name: "NAME", FieldType: schema.FieldTypeVarchar, Length: 20},
		},
		ColumnOrder: []string{"NAME"},
	}
	target := emptySchema()
	target.Tables["CUSTOMERS"] = &schema.Table{
		Name: "CUSTOMERS",
		Columns: map[string]*schema.Column{
			"NAME": {Name: "NAME", FieldType: schema.FieldTypeVarchar, Length: 60},
		},
		ColumnOrder: []string{"NAME"},
		IsEmpty:     false, // target has rows: an unsafe change must stay a warning
	}

	p := diff.Diff(master, target)

	if _, ok := findChange(p, diff.KindColumnAlter, "NAME"); ok {
		t.Fatalf("did not expect an automatic alter for a length-shrinking change, got: %+v", p.Changes)
	}
	if len(p.Warnings) != 1 {
		t.Fatalf("expected exactly 1 warning, got: %+v", p.Warnings)
	}
}

func TestDiffSameCategoryColumnChangeAppliedWhenTargetTableIsEmpty(t *testing.T) {
	// Same base type (INT64-backed fixed point): subtype differs (NUMERIC
	// vs DECIMAL) and master's precision is >= target's — a genuine widen,
	// just also relabeling the subtype. Firebird's ALTER COLUMN TYPE never
	// narrows (confirmed live), so this must stay widen-or-equal even
	// though the table is empty.
	master := emptySchema()
	master.Tables["CUSTOMERS"] = &schema.Table{
		Name: "CUSTOMERS",
		Columns: map[string]*schema.Column{
			"SCORE": {Name: "SCORE", FieldType: schema.FieldTypeInt64, SubType: 1, Precision: 18, Scale: -2},
		},
		ColumnOrder: []string{"SCORE"},
	}
	target := emptySchema()
	target.Tables["CUSTOMERS"] = &schema.Table{
		Name: "CUSTOMERS",
		Columns: map[string]*schema.Column{
			"SCORE": {Name: "SCORE", FieldType: schema.FieldTypeInt64, SubType: 2, Precision: 15, Scale: -2},
		},
		ColumnOrder: []string{"SCORE"},
		IsEmpty:     true, // no rows -> no data at risk, safe to retype
	}

	p := diff.Diff(master, target)

	c, ok := findChange(p, diff.KindColumnAlter, "SCORE")
	if !ok {
		t.Fatalf("expected an automatic alter for a same-category type change on an empty table, got changes=%+v warnings=%+v", p.Changes, p.Warnings)
	}
	if c.Column.SubType != 1 || c.Column.Precision != 18 {
		t.Errorf("expected the alter to use master's definition, got %+v", c.Column)
	}
	if len(p.Warnings) != 0 {
		t.Errorf("expected no warnings, got: %+v", p.Warnings)
	}
}

func TestDiffNarrowingColumnChangeStaysWarningEvenWhenTargetTableIsEmpty(t *testing.T) {
	// Regression test: confirmed against a live Firebird 2.5 instance that
	// ALTER COLUMN TYPE rejects narrowing outright ("Cannot change datatype
	// ... from base type INTEGER to SMALLINT is not supported", "New size
	// specified ... must be at least 40 characters") — a structural engine
	// limitation that an empty table does not unlock.
	master := emptySchema()
	master.Tables["CUSTOMERS"] = &schema.Table{
		Name: "CUSTOMERS",
		Columns: map[string]*schema.Column{
			"SCORE": {Name: "SCORE", FieldType: schema.FieldTypeInt64, SubType: 1, Precision: 15, Scale: -2},
		},
		ColumnOrder: []string{"SCORE"},
	}
	target := emptySchema()
	target.Tables["CUSTOMERS"] = &schema.Table{
		Name: "CUSTOMERS",
		Columns: map[string]*schema.Column{
			"SCORE": {Name: "SCORE", FieldType: schema.FieldTypeInt64, SubType: 2, Precision: 18, Scale: -2},
		},
		ColumnOrder: []string{"SCORE"},
		IsEmpty:     true,
	}

	p := diff.Diff(master, target)

	if _, ok := findChange(p, diff.KindColumnAlter, "SCORE"); ok {
		t.Fatalf("did not expect a narrowing type change to be applied even on an empty table, got: %+v", p.Changes)
	}
	if len(p.Warnings) != 1 {
		t.Fatalf("expected exactly 1 warning, got: %+v", p.Warnings)
	}
}

func TestDiffCrossCategoryColumnChangeStaysWarningEvenWhenTargetTableIsEmpty(t *testing.T) {
	// Confirmed against a live Firebird 2.5 instance: ALTER TABLE ... ALTER
	// COLUMN ... TYPE rejects crossing between fundamentally different type
	// categories (e.g. character <-> numeric) outright, regardless of
	// whether the table has rows — so this must never be attempted, empty
	// table or not.
	master := emptySchema()
	master.Tables["CUSTOMERS"] = &schema.Table{
		Name: "CUSTOMERS",
		Columns: map[string]*schema.Column{
			"STATUS": {Name: "STATUS", FieldType: schema.FieldTypeInteger},
		},
		ColumnOrder: []string{"STATUS"},
	}
	target := emptySchema()
	target.Tables["CUSTOMERS"] = &schema.Table{
		Name: "CUSTOMERS",
		Columns: map[string]*schema.Column{
			"STATUS": {Name: "STATUS", FieldType: schema.FieldTypeVarchar, Length: 10},
		},
		ColumnOrder: []string{"STATUS"},
		IsEmpty:     true,
	}

	p := diff.Diff(master, target)

	if _, ok := findChange(p, diff.KindColumnAlter, "STATUS"); ok {
		t.Fatalf("did not expect a cross-category type change to be applied even on an empty table, got: %+v", p.Changes)
	}
	if len(p.Warnings) != 1 {
		t.Fatalf("expected exactly 1 warning, got: %+v", p.Warnings)
	}
}

func TestDiffNullToNotNullNeverAppliedEvenWhenTargetTableIsEmpty(t *testing.T) {
	master := emptySchema()
	master.Tables["CUSTOMERS"] = &schema.Table{
		Name: "CUSTOMERS",
		Columns: map[string]*schema.Column{
			"NAME": {Name: "NAME", FieldType: schema.FieldTypeVarchar, Length: 60, NotNull: true},
		},
		ColumnOrder: []string{"NAME"},
	}
	target := emptySchema()
	target.Tables["CUSTOMERS"] = &schema.Table{
		Name: "CUSTOMERS",
		Columns: map[string]*schema.Column{
			"NAME": {Name: "NAME", FieldType: schema.FieldTypeVarchar, Length: 60, NotNull: false},
		},
		ColumnOrder: []string{"NAME"},
		IsEmpty:     true,
	}

	p := diff.Diff(master, target)

	if _, ok := findChange(p, diff.KindColumnAlter, "NAME"); ok {
		t.Fatalf("did not expect a NULL -> NOT NULL flip to be applied automatically, even on an empty table, got: %+v", p.Changes)
	}
	if len(p.Warnings) != 1 {
		t.Fatalf("expected exactly 1 warning, got: %+v", p.Warnings)
	}
}

func TestDiffNeverTouchesExistingGenerator(t *testing.T) {
	master := emptySchema()
	master.Generators["GEN_ID"] = &schema.Generator{Name: "GEN_ID"}
	target := emptySchema()
	target.Generators["GEN_ID"] = &schema.Generator{Name: "GEN_ID"}

	p := diff.Diff(master, target)

	if len(p.Changes) != 0 {
		t.Fatalf("expected no changes for an already-existing generator, got: %+v", p.Changes)
	}
}

func TestDiffNewGenerator(t *testing.T) {
	master := emptySchema()
	master.Generators["GEN_ID"] = &schema.Generator{Name: "GEN_ID"}
	target := emptySchema()

	p := diff.Diff(master, target)

	if _, ok := findChange(p, diff.KindGeneratorCreate, "GEN_ID"); !ok {
		t.Fatalf("expected a generator_create change, got: %+v", p.Changes)
	}
}

func TestDiffMultiEventTriggerIsCreated(t *testing.T) {
	master := emptySchema()
	master.Triggers["TRG_MULTI"] = &schema.Trigger{Name: "TRG_MULTI", TableName: "CUSTOMERS", RawType: 113, Phase: "BEFORE", Event: "INSERT OR UPDATE OR DELETE", MultiEvent: true}
	target := emptySchema()

	p := diff.Diff(master, target)

	if len(p.Changes) != 1 || p.Changes[0].Kind != diff.KindTriggerCreateOrAlter {
		t.Fatalf("expected trigger_create_or_alter change for multi-event trigger, got changes: %+v", p.Changes)
	}
	if len(p.Warnings) != 0 {
		t.Fatalf("expected 0 warnings, got: %+v", p.Warnings)
	}
}

func TestDiffProcedureBodyChangeSameSignature(t *testing.T) {
	master := emptySchema()
	master.Procedures["GET_X"] = &schema.Procedure{
		Name:   "GET_X",
		Source: "BEGIN SUSPEND; END",
		InputParams: []schema.Parameter{
			{Name: "P_ID", FieldType: schema.FieldTypeInteger},
		},
	}
	target := emptySchema()
	target.Procedures["GET_X"] = &schema.Procedure{
		Name:   "GET_X",
		Source: "BEGIN /* old */ SUSPEND; END",
		InputParams: []schema.Parameter{
			{Name: "P_ID", FieldType: schema.FieldTypeInteger},
		},
	}

	p := diff.Diff(master, target)

	if _, ok := findChange(p, diff.KindProcedureCreateOrAlter, "GET_X"); !ok {
		t.Fatalf("expected a procedure_create_or_alter change, got: %+v", p.Changes)
	}
}

func TestDiffProcedureSignatureChangeIsWarningOnly(t *testing.T) {
	master := emptySchema()
	master.Procedures["GET_X"] = &schema.Procedure{
		Name:   "GET_X",
		Source: "BEGIN SUSPEND; END",
		InputParams: []schema.Parameter{
			{Name: "P_ID", FieldType: schema.FieldTypeInteger},
			{Name: "P_EXTRA", FieldType: schema.FieldTypeInteger},
		},
	}
	target := emptySchema()
	target.Procedures["GET_X"] = &schema.Procedure{
		Name:   "GET_X",
		Source: "BEGIN /* old */ SUSPEND; END",
		InputParams: []schema.Parameter{
			{Name: "P_ID", FieldType: schema.FieldTypeInteger},
		},
	}

	p := diff.Diff(master, target)

	if _, ok := findChange(p, diff.KindProcedureCreateOrAlter, "GET_X"); !ok {
		t.Fatalf("expected procedure_create_or_alter change when signature changed, got: %+v", p.Changes)
	}
}

func TestDiffPKWithDifferentAutoGeneratedNameIsNotDuplicated(t *testing.T) {
	// Regression test: Firebird auto-generates names like "INTEG_943" for
	// unnamed PK constraints, and those counters are per-database, so the
	// same logical PK created independently on master and target will
	// almost never share a name. Matching by name alone previously tried
	// to add a second PK to a table that already had one — this failed
	// against a real production database pair.
	master := emptySchema()
	master.Tables["CUSTOMERS"] = &schema.Table{Name: "CUSTOMERS", Columns: map[string]*schema.Column{}, ColumnOrder: nil}
	master.Constraints["INTEG_943"] = &schema.Constraint{
		Name: "INTEG_943", TableName: "CUSTOMERS", Type: "PRIMARY KEY", Columns: []string{"ID"},
	}

	target := emptySchema()
	target.Tables["CUSTOMERS"] = &schema.Table{Name: "CUSTOMERS", Columns: map[string]*schema.Column{}, ColumnOrder: nil}
	target.Constraints["INTEG_120"] = &schema.Constraint{
		Name: "INTEG_120", TableName: "CUSTOMERS", Type: "PRIMARY KEY", Columns: []string{"ID"},
	}

	p := diff.Diff(master, target)

	if _, ok := findChange(p, diff.KindConstraintAddPK, "INTEG_943"); ok {
		t.Fatalf("did not expect a second PK to be planned for a table that already has one, got: %+v", p.Changes)
	}
}

func TestDiffPKColumnMismatchDropsOldAndCreatesNew(t *testing.T) {
	// Found analyzing a real production case: BOLETO's PK on master covers
	// 3 columns, but target's existing PK (auto-named, different from
	// master's) only covers 2 — previously silently ignored (any PK on the
	// table short-circuited the check). A PK holds no data, so replacing
	// it is safe: drop the stale one, then create master's exact version.
	master := emptySchema()
	master.Tables["BOLETO"] = &schema.Table{
		Name: "BOLETO",
		Columns: map[string]*schema.Column{
			"BOL_LOJA": {Name: "BOL_LOJA", NotNull: true}, "BOL_QUANDO": {Name: "BOL_QUANDO", NotNull: true},
			"BOL_NOSSONUMERO": {Name: "BOL_NOSSONUMERO", NotNull: true},
		},
	}
	master.Constraints["INTEG_653"] = &schema.Constraint{
		Name: "INTEG_653", TableName: "BOLETO", Type: "PRIMARY KEY",
		Columns: []string{"BOL_LOJA", "BOL_QUANDO", "BOL_NOSSONUMERO"},
	}

	target := emptySchema()
	target.Tables["BOLETO"] = &schema.Table{
		Name: "BOLETO",
		Columns: map[string]*schema.Column{
			"BOL_LOJA": {Name: "BOL_LOJA", NotNull: true}, "BOL_QUANDO": {Name: "BOL_QUANDO", NotNull: true},
			"BOL_NOSSONUMERO": {Name: "BOL_NOSSONUMERO", NotNull: true},
		},
	}
	target.Constraints["INTEG_653"] = &schema.Constraint{
		Name: "INTEG_653", TableName: "BOLETO", Type: "PRIMARY KEY",
		Columns: []string{"BOL_LOJA", "BOL_QUANDO"},
	}

	p := diff.Diff(master, target)

	dropChange, ok := findChange(p, diff.KindConstraintDrop, "INTEG_653")
	if !ok || dropChange.TableName != "BOLETO" {
		t.Fatalf("expected the stale PK to be dropped, got changes=%+v", p.Changes)
	}
	addChange, ok := findChange(p, diff.KindConstraintAddPK, "INTEG_653")
	if !ok || len(addChange.Constraint.Columns) != 3 {
		t.Fatalf("expected the new 3-column PK to be created, got changes=%+v", p.Changes)
	}

	dropIdx := findChangeIndex(p, diff.KindConstraintDrop, "INTEG_653")
	addIdx := findChangeIndex(p, diff.KindConstraintAddPK, "INTEG_653")
	if dropIdx >= addIdx {
		t.Errorf("expected drop before add, got dropIdx=%d addIdx=%d", dropIdx, addIdx)
	}
}

func TestDiffPKMismatchNotDroppedWhenReplacementColumnIsNullable(t *testing.T) {
	// Regression test: found running against a real production database
	// that BOLETO's PK needed a nullable column added to the key — the
	// replacement can't be created (this tool never flips NULL -> NOT
	// NULL), so dropping the old PK first would leave the table with no
	// PK at all. The stale-but-functional PK must be left alone instead.
	master := emptySchema()
	master.Tables["BOLETO"] = &schema.Table{
		Name: "BOLETO",
		Columns: map[string]*schema.Column{
			"BOL_LOJA": {Name: "BOL_LOJA", NotNull: true}, "BOL_QUANDO": {Name: "BOL_QUANDO", NotNull: true},
			"BOL_NOSSONUMERO": {Name: "BOL_NOSSONUMERO", NotNull: true},
		},
	}
	master.Constraints["INTEG_653"] = &schema.Constraint{
		Name: "INTEG_653", TableName: "BOLETO", Type: "PRIMARY KEY",
		Columns: []string{"BOL_LOJA", "BOL_QUANDO", "BOL_NOSSONUMERO"},
	}

	target := emptySchema()
	target.Tables["BOLETO"] = &schema.Table{
		Name: "BOLETO",
		Columns: map[string]*schema.Column{
			"BOL_LOJA": {Name: "BOL_LOJA", NotNull: true}, "BOL_QUANDO": {Name: "BOL_QUANDO", NotNull: true},
			"BOL_NOSSONUMERO": {Name: "BOL_NOSSONUMERO", NotNull: false}, // still nullable
		},
	}
	target.Constraints["INTEG_653"] = &schema.Constraint{
		Name: "INTEG_653", TableName: "BOLETO", Type: "PRIMARY KEY",
		Columns: []string{"BOL_LOJA", "BOL_QUANDO"},
	}

	p := diff.Diff(master, target)

	if _, ok := findChange(p, diff.KindConstraintDrop, "INTEG_653"); ok {
		t.Fatalf("did not expect the stale PK to be dropped when its replacement can't be created yet, got: %+v", p.Changes)
	}
	if _, ok := findChange(p, diff.KindConstraintAddPK, "INTEG_653"); ok {
		t.Fatalf("did not expect a new PK to be added either, got: %+v", p.Changes)
	}
}

func TestDiffPKOrphanedWhenMasterNoLongerHasOne(t *testing.T) {
	master := emptySchema()
	master.Tables["T"] = &schema.Table{Name: "T", Columns: map[string]*schema.Column{"ID": {Name: "ID"}}}
	// No PK on master for T.

	target := emptySchema()
	target.Tables["T"] = &schema.Table{Name: "T", Columns: map[string]*schema.Column{"ID": {Name: "ID"}}}
	target.Constraints["PK_T"] = &schema.Constraint{Name: "PK_T", TableName: "T", Type: "PRIMARY KEY", Columns: []string{"ID"}}

	p := diff.Diff(master, target)

	if _, ok := findChange(p, diff.KindConstraintDrop, "PK_T"); !ok {
		t.Fatalf("expected the orphaned PK to be dropped, got: %+v", p.Changes)
	}
}

func TestDiffFKRuleMismatchDropsOldAndCreatesNew(t *testing.T) {
	// Found analyzing a real production case: CLIENTE_LOCALENTREGA's FK on
	// master no longer has ON UPDATE CASCADE, but target's existing FK
	// (same table/columns/ref) still does — previously invisible, since
	// the match key didn't include the rules at all.
	master := emptySchema()
	master.Tables["CLIENTE"] = &schema.Table{Name: "CLIENTE", Columns: map[string]*schema.Column{}}
	master.Constraints["FK_X"] = &schema.Constraint{
		Name: "FK_X", TableName: "CLIENTE_LOCALENTREGA", Type: "FOREIGN KEY",
		Columns: []string{"CLE_CLIENTE"}, RefTableName: "CLIENTE", RefColumns: []string{"CODIGO"},
		DeleteRule: "CASCADE",
	}
	target := emptySchema()
	target.Tables["CLIENTE"] = &schema.Table{Name: "CLIENTE", Columns: map[string]*schema.Column{}}
	target.Constraints["FK_X"] = &schema.Constraint{
		Name: "FK_X", TableName: "CLIENTE_LOCALENTREGA", Type: "FOREIGN KEY",
		Columns: []string{"CLE_CLIENTE"}, RefTableName: "CLIENTE", RefColumns: []string{"CODIGO"},
		UpdateRule: "CASCADE", DeleteRule: "CASCADE",
	}

	p := diff.Diff(master, target)

	if _, ok := findChange(p, diff.KindConstraintDrop, "FK_X"); !ok {
		t.Fatalf("expected the stale FK (wrong rule) to be dropped, got: %+v", p.Changes)
	}
	if _, ok := findChange(p, diff.KindConstraintAddFK, "FK_X"); !ok {
		t.Fatalf("expected the corrected FK to be created, got: %+v", p.Changes)
	}
}

func TestDiffOrphanedFKDroppedBeforeOrphanedPK(t *testing.T) {
	// An FK on some other table might reference this table's PK, so any FK
	// drop must be ordered before any PK/UNIQUE drop.
	master := emptySchema() // master wants neither the FK nor the PK anymore

	target := emptySchema()
	target.Constraints["FK_ORPHAN"] = &schema.Constraint{
		Name: "FK_ORPHAN", TableName: "CHILD", Type: "FOREIGN KEY",
		Columns: []string{"PARENT_ID"}, RefTableName: "PARENT", RefColumns: []string{"ID"},
	}
	target.Constraints["PK_ORPHAN"] = &schema.Constraint{
		Name: "PK_ORPHAN", TableName: "PARENT", Type: "PRIMARY KEY", Columns: []string{"ID"},
	}

	p := diff.Diff(master, target)

	fkIdx := findChangeIndex(p, diff.KindConstraintDrop, "FK_ORPHAN")
	pkIdx := findChangeIndex(p, diff.KindConstraintDrop, "PK_ORPHAN")
	if fkIdx == -1 || pkIdx == -1 {
		t.Fatalf("expected both orphaned constraints to be dropped, got: %+v", p.Changes)
	}
	if fkIdx >= pkIdx {
		t.Errorf("expected FK drop before PK drop, got fkIdx=%d pkIdx=%d", fkIdx, pkIdx)
	}
}

func TestDiffOrphanedCheckDropped(t *testing.T) {
	master := emptySchema()
	target := emptySchema()
	target.Constraints["CHK_OLD"] = &schema.Constraint{
		Name: "CHK_OLD", TableName: "T", Type: "CHECK", CheckSource: "CHECK (X > 0)",
	}

	p := diff.Diff(master, target)

	if _, ok := findChange(p, diff.KindConstraintDrop, "CHK_OLD"); !ok {
		t.Fatalf("expected the orphaned CHECK to be dropped, got: %+v", p.Changes)
	}
}

func TestDiffProceduresOrderedBeforeViewsAndTriggers(t *testing.T) {
	// Regression test: confirmed running this tool against real production
	// databases that triggers routinely call helper procedures, and views
	// can select from a selectable stored procedure — Firebird validates
	// those references at CREATE time, so procedures must land first.
	master := emptySchema()
	master.Procedures["GET_HEX_UUID"] = &schema.Procedure{Name: "GET_HEX_UUID", Source: "BEGIN SUSPEND; END"}
	master.Tables["CUSTOMERS"] = &schema.Table{Name: "CUSTOMERS", Columns: map[string]*schema.Column{}, ColumnOrder: nil}
	master.Views["V_X"] = &schema.View{Name: "V_X", Source: "SELECT 1 FROM GET_HEX_UUID"}
	master.Triggers["TRG_X"] = &schema.Trigger{
		Name: "TRG_X", TableName: "CUSTOMERS", Phase: "BEFORE", Event: "INSERT",
		Source: "AS BEGIN NEW.ID = GET_HEX_UUID; END",
	}
	target := emptySchema()
	target.Tables["CUSTOMERS"] = &schema.Table{Name: "CUSTOMERS", Columns: map[string]*schema.Column{}, ColumnOrder: nil}

	p := diff.Diff(master, target)

	procIdx := findChangeIndex(p, diff.KindProcedureCreateOrAlter, "GET_HEX_UUID")
	viewIdx := findChangeIndex(p, diff.KindViewCreateOrAlter, "V_X")
	trgIdx := findChangeIndex(p, diff.KindTriggerCreateOrAlter, "TRG_X")

	if procIdx == -1 || viewIdx == -1 || trgIdx == -1 {
		t.Fatalf("expected all three changes to be planned, got: %+v", p.Changes)
	}
	if !(procIdx < viewIdx && procIdx < trgIdx) {
		t.Errorf("expected procedure to be ordered before view and trigger, got procIdx=%d viewIdx=%d trgIdx=%d", procIdx, viewIdx, trgIdx)
	}
}

func TestDiffDefaultMismatchEmitsUpdateChange(t *testing.T) {
	master := emptySchema()
	master.Tables["CUSTOMERS"] = &schema.Table{
		Name: "CUSTOMERS",
		Columns: map[string]*schema.Column{
			"STATUS": {Name: "STATUS", FieldType: schema.FieldTypeInteger, DefaultSource: "DEFAULT 1"},
		},
		ColumnOrder: []string{"STATUS"},
	}
	target := emptySchema()
	target.Tables["CUSTOMERS"] = &schema.Table{
		Name: "CUSTOMERS",
		Columns: map[string]*schema.Column{
			"STATUS": {Name: "STATUS", FieldType: schema.FieldTypeInteger, DefaultSource: "DEFAULT 0"},
		},
		ColumnOrder: []string{"STATUS"},
	}

	p := diff.Diff(master, target)

	if _, ok := findChange(p, diff.KindColumnDefaultUpdate, "STATUS"); !ok {
		t.Fatalf("expected a column_default_update change for STATUS's default mismatch, got: %+v", p.Changes)
	}
}

func TestDiffColumnPositionInsertedInMiddle(t *testing.T) {
	// Master added column X between A and B: A,X,B,C — target still has
	// A,B,C at their original positions. B and C must shift right, and X
	// (once added, in a future run) will land wherever the reposition pass
	// puts it — here we only test the already-existing columns' shift.
	master := emptySchema()
	master.Tables["T"] = &schema.Table{
		Name: "T",
		Columns: map[string]*schema.Column{
			"A": {Name: "A", Position: 0}, "X": {Name: "X", Position: 1},
			"B": {Name: "B", Position: 2}, "C": {Name: "C", Position: 3},
		},
		ColumnOrder: []string{"A", "X", "B", "C"},
	}
	target := emptySchema()
	target.Tables["T"] = &schema.Table{
		Name: "T",
		Columns: map[string]*schema.Column{
			"A": {Name: "A", Position: 0}, "B": {Name: "B", Position: 1}, "C": {Name: "C", Position: 2},
		},
		ColumnOrder: []string{"A", "B", "C"},
	}

	p := diff.Diff(master, target)

	if _, ok := findChange(p, diff.KindColumnReposition, "A"); ok {
		t.Errorf("did not expect A to be repositioned (already correct), got: %+v", p.Changes)
	}
	b, ok := findChange(p, diff.KindColumnReposition, "B")
	if !ok || b.NewPosition != 2 {
		t.Errorf("expected B repositioned to 2, got ok=%v change=%+v", ok, b)
	}
	c, ok := findChange(p, diff.KindColumnReposition, "C")
	if !ok || c.NewPosition != 3 {
		t.Errorf("expected C repositioned to 3, got ok=%v change=%+v", ok, c)
	}
}

func TestDiffColumnPositionLegacyExtraColumnPushedToEnd(t *testing.T) {
	master := emptySchema()
	master.Tables["T"] = &schema.Table{
		Name: "T",
		Columns: map[string]*schema.Column{
			"A": {Name: "A", Position: 0}, "B": {Name: "B", Position: 1},
		},
		ColumnOrder: []string{"A", "B"},
	}
	target := emptySchema()
	target.Tables["T"] = &schema.Table{
		Name: "T",
		Columns: map[string]*schema.Column{
			"LEGACY": {Name: "LEGACY", Position: 0}, "A": {Name: "A", Position: 1}, "B": {Name: "B", Position: 2},
		},
		ColumnOrder: []string{"LEGACY", "A", "B"},
	}

	p := diff.Diff(master, target)

	a, ok := findChange(p, diff.KindColumnReposition, "A")
	if !ok || a.NewPosition != 0 {
		t.Errorf("expected A repositioned to 0, got ok=%v change=%+v", ok, a)
	}
	b, ok := findChange(p, diff.KindColumnReposition, "B")
	if !ok || b.NewPosition != 1 {
		t.Errorf("expected B repositioned to 1, got ok=%v change=%+v", ok, b)
	}
	legacy, ok := findChange(p, diff.KindColumnReposition, "LEGACY")
	if !ok || legacy.NewPosition != 2 {
		t.Errorf("expected LEGACY pushed to position 2 (after all master columns), got ok=%v change=%+v", ok, legacy)
	}
}

func TestDiffColumnPositionNoChangeWhenAlreadyMatching(t *testing.T) {
	master := emptySchema()
	master.Tables["T"] = &schema.Table{
		Name: "T",
		Columns: map[string]*schema.Column{
			"A": {Name: "A", Position: 0}, "B": {Name: "B", Position: 1},
		},
		ColumnOrder: []string{"A", "B"},
	}
	target := emptySchema()
	target.Tables["T"] = &schema.Table{
		Name: "T",
		Columns: map[string]*schema.Column{
			"A": {Name: "A", Position: 0}, "B": {Name: "B", Position: 1},
		},
		ColumnOrder: []string{"A", "B"},
	}

	p := diff.Diff(master, target)

	for _, c := range p.Changes {
		if c.Kind == diff.KindColumnReposition {
			t.Errorf("did not expect any reposition change, got: %+v", c)
		}
	}
}

func TestDiffColumnPositionAlsoRepositionsColumnAddedThisSameRun(t *testing.T) {
	// NEWCOL doesn't exist on target yet, so diffColumns (called earlier)
	// already emits a KindColumnAdd for it — Firebird will append it at
	// the end. This pass must still emit a reposition for it (to slot 1)
	// and shift B to 2, so a single Sync run lands the exact master order
	// instead of needing a second run to notice NEWCOL now exists.
	master := emptySchema()
	master.Tables["T"] = &schema.Table{
		Name: "T",
		Columns: map[string]*schema.Column{
			"A": {Name: "A", Position: 0}, "NEWCOL": {Name: "NEWCOL", Position: 1}, "B": {Name: "B", Position: 2},
		},
		ColumnOrder: []string{"A", "NEWCOL", "B"},
	}
	target := emptySchema()
	target.Tables["T"] = &schema.Table{
		Name: "T",
		Columns: map[string]*schema.Column{
			"A": {Name: "A", Position: 0}, "B": {Name: "B", Position: 1},
		},
		ColumnOrder: []string{"A", "B"},
	}

	p := diff.Diff(master, target)

	if _, ok := findChange(p, diff.KindColumnAdd, "NEWCOL"); !ok {
		t.Fatalf("expected NEWCOL to be added, got: %+v", p.Changes)
	}
	newcol, ok := findChange(p, diff.KindColumnReposition, "NEWCOL")
	if !ok || newcol.NewPosition != 1 {
		t.Errorf("expected NEWCOL repositioned to 1, got ok=%v change=%+v", ok, newcol)
	}
	b, ok := findChange(p, diff.KindColumnReposition, "B")
	if !ok || b.NewPosition != 2 {
		t.Errorf("expected B repositioned to 2, got ok=%v change=%+v", ok, b)
	}
}

func TestDiffPKSkippedWhenTargetColumnIsNullable(t *testing.T) {
	// Regression test: confirmed running this tool against a real
	// production database that creating a PK on a column target already
	// has as nullable fails outright — and this tool never flips
	// NULL -> NOT NULL, so the PK must be skipped (warned), not attempted.
	master := emptySchema()
	master.Tables["UNIDADE"] = &schema.Table{
		Name:        "UNIDADE",
		Columns:     map[string]*schema.Column{"UNI_CODIGO": {Name: "UNI_CODIGO", FieldType: schema.FieldTypeVarchar, Length: 2, NotNull: true}},
		ColumnOrder: []string{"UNI_CODIGO"},
	}
	master.Constraints["PK_UNIDADE"] = &schema.Constraint{
		Name: "PK_UNIDADE", TableName: "UNIDADE", Type: "PRIMARY KEY", Columns: []string{"UNI_CODIGO"},
	}

	target := emptySchema()
	target.Tables["UNIDADE"] = &schema.Table{
		Name:        "UNIDADE",
		Columns:     map[string]*schema.Column{"UNI_CODIGO": {Name: "UNI_CODIGO", FieldType: schema.FieldTypeVarchar, Length: 2, NotNull: false}},
		ColumnOrder: []string{"UNI_CODIGO"},
	}

	p := diff.Diff(master, target)

	if _, ok := findChange(p, diff.KindConstraintAddPK, "PK_UNIDADE"); !ok {
		t.Fatalf("expected PK_UNIDADE to be planned when its column is set to NOT NULL, got: %+v", p.Changes)
	}
	if _, ok := findChange(p, diff.KindColumnNullFlagSet, "UNI_CODIGO"); !ok {
		t.Fatalf("expected column_null_flag_set for UNI_CODIGO, got: %+v", p.Changes)
	}
}

func TestDiffForeignKeyDependencyOrderWithinSamePlan(t *testing.T) {
	master := emptySchema()
	master.Tables["CUSTOMERS"] = &schema.Table{
		Name:        "CUSTOMERS",
		Columns:     map[string]*schema.Column{"ID": {Name: "ID", FieldType: schema.FieldTypeInteger, NotNull: true}},
		ColumnOrder: []string{"ID"},
	}
	master.Tables["ORDERS"] = &schema.Table{
		Name:        "ORDERS",
		Columns:     map[string]*schema.Column{"CUSTOMER_ID": {Name: "CUSTOMER_ID", FieldType: schema.FieldTypeInteger}},
		ColumnOrder: []string{"CUSTOMER_ID"},
	}
	master.Constraints["FK_ORDERS_CUSTOMER"] = &schema.Constraint{
		Name: "FK_ORDERS_CUSTOMER", TableName: "ORDERS", Type: "FOREIGN KEY",
		Columns: []string{"CUSTOMER_ID"}, RefTableName: "CUSTOMERS", RefColumns: []string{"ID"},
	}
	target := emptySchema() // both tables missing on target

	p := diff.Diff(master, target)

	if _, ok := findChange(p, diff.KindConstraintAddFK, "FK_ORDERS_CUSTOMER"); !ok {
		t.Fatalf("expected the FK to still be planned since master has both tables, got changes=%+v warnings=%+v", p.Changes, p.Warnings)
	}
}

func TestDiffViewWithLegacyRewrittenSourceIsRecreatedOnceToHeal(t *testing.T) {
	// A target view created by an earlier version of this tool stores the
	// rewritten "SELECT <cols>" source. Since pkg/ddl now patches
	// RDB$VIEW_SOURCE back to master's original text after creating, the
	// diff uses strict source equality: the legacy view is recreated exactly
	// once, healing its stored source into the byte-identical form.
	master := emptySchema()
	master.Views["VI_MOVECF"] = &schema.View{
		Name:    "VI_MOVECF",
		Source:  "Select * from movecf",
		Columns: []string{"MOV_LANC", "MOV_DATA"},
	}
	target := emptySchema()
	target.Views["VI_MOVECF"] = &schema.View{
		Name:    "VI_MOVECF",
		Source:  `SELECT "MOV_LANC", "MOV_DATA" from movecf`,
		Columns: []string{"MOV_LANC", "MOV_DATA"},
	}

	p := diff.Diff(master, target)

	if _, ok := findChange(p, diff.KindViewCreateOrAlter, "VI_MOVECF"); !ok {
		t.Fatalf("expected a healing view change for a legacy rewritten source, got: %+v", p.Changes)
	}
}

func TestDiffViewWithGenuinelyDifferentSourceIsRecreated(t *testing.T) {
	master := emptySchema()
	master.Views["V"] = &schema.View{Name: "V", Source: "Select * from a", Columns: []string{"X"}}
	target := emptySchema()
	target.Views["V"] = &schema.View{Name: "V", Source: "Select * from b", Columns: []string{"X"}}

	p := diff.Diff(master, target)

	if _, ok := findChange(p, diff.KindViewCreateOrAlter, "V"); !ok {
		t.Fatalf("expected a view change for a genuinely different source, got: %+v", p.Changes)
	}
}

func TestDiffIndexDefinitionMismatchRecreatesNonUnique(t *testing.T) {
	// Real case: RECEBER_IDX2 is (DOC) on master but (DOC, LOJA) on target.
	master := emptySchema()
	master.Indexes["RECEBER_IDX2"] = &schema.Index{
		Name: "RECEBER_IDX2", TableName: "RECEBER", Columns: []string{"DOC"},
	}
	target := emptySchema()
	target.Indexes["RECEBER_IDX2"] = &schema.Index{
		Name: "RECEBER_IDX2", TableName: "RECEBER", Columns: []string{"DOC", "LOJA"},
	}

	p := diff.Diff(master, target)

	if _, ok := findChange(p, diff.KindIndexRecreate, "RECEBER_IDX2"); !ok {
		t.Fatalf("expected an index_recreate change, got: %+v", p.Changes)
	}
	if len(p.Warnings) != 0 {
		t.Errorf("expected no warnings, got: %+v", p.Warnings)
	}
}

func TestDiffIndexDefinitionMismatchStaysWarningWhenMasterIsUnique(t *testing.T) {
	// Creating a UNIQUE index can fail against duplicate rows already on
	// target, which would leave target with no index at all after the DROP.
	master := emptySchema()
	master.Indexes["IDX"] = &schema.Index{
		Name: "IDX", TableName: "T", Unique: true, Columns: []string{"A"},
	}
	target := emptySchema()
	target.Indexes["IDX"] = &schema.Index{
		Name: "IDX", TableName: "T", Columns: []string{"A", "B"},
	}

	p := diff.Diff(master, target)

	if _, ok := findChange(p, diff.KindIndexRecreate, "IDX"); ok {
		t.Fatalf("expected no index_recreate for a UNIQUE master index, got: %+v", p.Changes)
	}
	if len(p.Warnings) != 1 {
		t.Fatalf("expected exactly one warning, got: %+v", p.Warnings)
	}
}

func TestDiffOrphanedTriggerDropped(t *testing.T) {
	// Real case: NCM_BIU0 existed on target but master no longer has it.
	master := emptySchema()
	target := emptySchema()
	target.Triggers["NCM_BIU0"] = &schema.Trigger{
		Name: "NCM_BIU0", TableName: "NCM", Phase: "BEFORE", Event: "INSERT", Source: "AS BEGIN END",
	}

	p := diff.Diff(master, target)

	if _, ok := findChange(p, diff.KindTriggerDrop, "NCM_BIU0"); !ok {
		t.Fatalf("expected a trigger_drop change for NCM_BIU0, got: %+v", p.Changes)
	}
}

func TestDiffTriggerPresentOnBothIsNotDropped(t *testing.T) {
	trg := &schema.Trigger{Name: "T_BI", TableName: "T", Phase: "BEFORE", Event: "INSERT", Source: "AS BEGIN END"}
	master := emptySchema()
	master.Triggers["T_BI"] = trg
	target := emptySchema()
	target.Triggers["T_BI"] = &schema.Trigger{Name: "T_BI", TableName: "T", Phase: "BEFORE", Event: "INSERT", Source: "AS BEGIN END"}

	p := diff.Diff(master, target)

	if _, ok := findChange(p, diff.KindTriggerDrop, "T_BI"); ok {
		t.Fatalf("expected no trigger_drop for a trigger master still has, got: %+v", p.Changes)
	}
}

func TestDiffNumericToDecimalWidenIsSafeEvenWithRows(t *testing.T) {
	// NUMERIC(4,1) (SMALLINT storage, sub_type 1) -> DECIMAL(4,1) (INTEGER
	// storage, sub_type 2) is a plain integer widening, safe with data.
	master := emptySchema()
	master.Tables["JK_FIELDS"] = &schema.Table{
		Name: "JK_FIELDS",
		Columns: map[string]*schema.Column{"TAMANHO": {
			Name: "TAMANHO", FieldType: schema.FieldTypeInteger, SubType: 2, Precision: 4, Scale: -1,
		}},
		ColumnOrder: []string{"TAMANHO"},
	}
	target := emptySchema()
	target.Tables["JK_FIELDS"] = &schema.Table{
		Name: "JK_FIELDS",
		Columns: map[string]*schema.Column{"TAMANHO": {
			Name: "TAMANHO", FieldType: schema.FieldTypeSmallint, SubType: 1, Precision: 4, Scale: -1,
		}},
		ColumnOrder: []string{"TAMANHO"},
		IsEmpty:     false,
	}

	p := diff.Diff(master, target)

	c, ok := findChange(p, diff.KindColumnAlter, "TAMANHO")
	if !ok {
		t.Fatalf("expected a column_alter change, got changes=%+v warnings=%+v", p.Changes, p.Warnings)
	}
	if c.Column.SubType != 2 || c.Column.FieldType != schema.FieldTypeInteger {
		t.Errorf("expected master's DECIMAL/INTEGER definition to be applied, got: %+v", c.Column)
	}
}

func TestDiffOrphanedTableConstraintsNotDroppedSeparately(t *testing.T) {
	// Dropping the orphaned table already removes its constraints; a
	// separate DROP CONSTRAINT would only fail with "Table unknown" after.
	master := emptySchema()
	target := emptySchema()
	target.Tables["GARCOM"] = &schema.Table{
		Name:        "GARCOM",
		Columns:     map[string]*schema.Column{"ID": {Name: "ID", FieldType: schema.FieldTypeInteger, NotNull: true}},
		ColumnOrder: []string{"ID"},
	}
	target.Constraints["INTEG_8"] = &schema.Constraint{
		Name: "INTEG_8", TableName: "GARCOM", Type: "PRIMARY KEY", Columns: []string{"ID"},
	}

	p := diff.Diff(master, target)

	if _, ok := findChange(p, diff.KindTableDrop, "GARCOM"); !ok {
		t.Fatalf("expected a table_drop for GARCOM, got: %+v", p.Changes)
	}
	if _, ok := findChange(p, diff.KindConstraintDrop, "INTEG_8"); ok {
		t.Fatalf("expected no separate constraint_drop for a table being dropped whole, got: %+v", p.Changes)
	}
}

func TestDiffOrphanedTriggerOnOrphanedTableNotDroppedSeparately(t *testing.T) {
	master := emptySchema()
	target := emptySchema()
	target.Tables["GARCOM"] = &schema.Table{
		Name:        "GARCOM",
		Columns:     map[string]*schema.Column{"ID": {Name: "ID", FieldType: schema.FieldTypeInteger}},
		ColumnOrder: []string{"ID"},
	}
	target.Triggers["GARCOM_BI"] = &schema.Trigger{
		Name: "GARCOM_BI", TableName: "GARCOM", Phase: "BEFORE", Event: "INSERT", Source: "AS BEGIN END",
	}

	p := diff.Diff(master, target)

	if _, ok := findChange(p, diff.KindTriggerDrop, "GARCOM_BI"); ok {
		t.Fatalf("expected no separate trigger_drop for a trigger on a table being dropped whole, got: %+v", p.Changes)
	}
}

func TestDiffViewWithQualifiedRewrittenSourceIsRecreatedOnceToHeal(t *testing.T) {
	master := emptySchema()
	master.Views["VI_SAIDA"] = &schema.View{
		Name:    "VI_SAIDA",
		Source:  "select * from MOVSAIDA",
		Columns: []string{"MS_LANC"},
		ColumnDetail: []schema.ViewColumn{
			{Name: "MS_LANC", BaseField: "MS_LANC", Context: "MOVSAIDA"},
		},
	}
	target := emptySchema()
	target.Views["VI_SAIDA"] = &schema.View{
		Name:    "VI_SAIDA",
		Source:  `SELECT "MOVSAIDA"."MS_LANC" from MOVSAIDA`,
		Columns: []string{"MS_LANC"},
	}

	p := diff.Diff(master, target)

	if _, ok := findChange(p, diff.KindViewCreateOrAlter, "VI_SAIDA"); !ok {
		t.Fatalf("expected a healing view change for a legacy qualified rewritten source, got: %+v", p.Changes)
	}
}

func TestDiffNewTableEmitsDescriptionsInSamePlan(t *testing.T) {
	// CREATE TABLE / ALTER TABLE ADD carry no descriptions, so they must be
	// emitted alongside the create — not discovered only on the next run.
	master := emptySchema()
	master.Tables["TABAUX4"] = &schema.Table{
		Name:        "TABAUX4",
		Description: "Thomson Reuters - Dominio",
		Columns: map[string]*schema.Column{"ID": {
			Name: "ID", FieldType: schema.FieldTypeInteger, Description: "chave",
		}},
		ColumnOrder: []string{"ID"},
	}
	target := emptySchema()

	p := diff.Diff(master, target)

	if _, ok := findChange(p, diff.KindTableDescriptionUpdate, "TABAUX4"); !ok {
		t.Fatalf("expected a table_description_update alongside the create, got: %+v", p.Changes)
	}
	if _, ok := findChange(p, diff.KindColumnDescriptionUpdate, "ID"); !ok {
		t.Fatalf("expected a column_description_update alongside the create, got: %+v", p.Changes)
	}
}

func TestDiffNewColumnEmitsDescriptionInSamePlan(t *testing.T) {
	master := emptySchema()
	master.Tables["BANCO"] = &schema.Table{
		Name: "BANCO",
		Columns: map[string]*schema.Column{"BAN_PIX": {
			Name: "BAN_PIX", FieldType: schema.FieldTypeInteger, Description: "Se sera exibido ou nao o qrcode do pix",
		}},
		ColumnOrder: []string{"BAN_PIX"},
	}
	target := emptySchema()
	target.Tables["BANCO"] = &schema.Table{
		Name:        "BANCO",
		Columns:     map[string]*schema.Column{},
		ColumnOrder: []string{},
	}

	p := diff.Diff(master, target)

	if _, ok := findChange(p, diff.KindColumnAdd, "BAN_PIX"); !ok {
		t.Fatalf("expected a column_add, got: %+v", p.Changes)
	}
	if _, ok := findChange(p, diff.KindColumnDescriptionUpdate, "BAN_PIX"); !ok {
		t.Fatalf("expected a column_description_update alongside the add, got: %+v", p.Changes)
	}
}

func TestDiffTextColumnComparedInCharactersNotBytes(t *testing.T) {
	// Legacy master metadata: VARCHAR(20) charset NONE with byte length 22
	// but character length 20 — no DDL can reproduce 22 bytes, so comparing
	// bytes would re-emit a no-op ALTER forever (real case: EMPRESA.INSCRICAO).
	master := emptySchema()
	master.Tables["EMPRESA"] = &schema.Table{
		Name: "EMPRESA",
		Columns: map[string]*schema.Column{"INSCRICAO": {
			Name: "INSCRICAO", FieldType: schema.FieldTypeVarchar, Length: 22, CharLength: 20,
		}},
		ColumnOrder: []string{"INSCRICAO"},
	}
	target := emptySchema()
	target.Tables["EMPRESA"] = &schema.Table{
		Name: "EMPRESA",
		Columns: map[string]*schema.Column{"INSCRICAO": {
			Name: "INSCRICAO", FieldType: schema.FieldTypeVarchar, Length: 20, CharLength: 20,
		}},
		ColumnOrder: []string{"INSCRICAO"},
	}

	p := diff.Diff(master, target)

	if _, ok := findChange(p, diff.KindColumnAlter, "INSCRICAO"); ok {
		t.Fatalf("expected no column_alter for equal character lengths, got: %+v", p.Changes)
	}
	if len(p.Warnings) != 0 {
		t.Errorf("expected no warnings, got: %+v", p.Warnings)
	}
}
