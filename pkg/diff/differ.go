package diff

import (
	"fmt"
	"strings"

	"godbcompare/pkg/schema"
)

// Diff compares master against target and returns the additive Plan.
// Changes are appended in dependency order: domains, generators, new
// tables, new/altered columns, indexes, PK/UNIQUE constraints, FK
// constraints, CHECK constraints, procedures, views, triggers — this is
// also the order pkg/apply executes them in.
//
// Procedures come before views and triggers (not last, as originally
// planned): confirmed running this tool against real production databases
// that triggers routinely call helper procedures (e.g. a BEFORE INSERT
// trigger calling a UUID-generator procedure) and views can select from a
// selectable stored procedure — Firebird validates those references at
// CREATE time, so the procedure must already exist. Procedure-to-procedure
// calls remain fine either way, since Firebird only validates those at
// execution time.
func Diff(master, target *schema.Schema) *Plan {
	p := &Plan{}

	diffDomains(master, target, p)
	diffGenerators(master, target, p)
	diffTables(master, target, p)
	// Orphan drops go dependents-first: a trigger or procedure that
	// references an orphaned table blocks DROP TABLE with "cannot delete
	// COLUMN ...: there are N dependencies" (confirmed live: TURNO/TURNO1
	// failed to drop while an orphaned procedure still referenced them,
	// and dropped cleanly once it was gone).
	diffOrphanedTriggers(master, target, p)
	diffOrphanedProcedures(master, target, p)
	diffOrphanedTables(master, target, p)
	diffColumnPositions(master, target, p)
	diffIndexes(master, target, p)
	diffOrphanedOrReplacedConstraints(master, target, p)
	diffConstraints(master, target, p, "PRIMARY KEY", "UNIQUE")
	diffConstraints(master, target, p, "FOREIGN KEY")
	diffConstraints(master, target, p, "CHECK")
	diffProcedures(master, target, p)
	diffViews(master, target, p)
	diffTriggers(master, target, p)
	diffGrants(master, target, p)

	return p
}

func diffDomains(master, target *schema.Schema, p *Plan) {
	for name, d := range master.Domains {
		td, ok := target.Domains[name]
		if !ok {
			p.addChange(Change{Kind: KindDomainCreate, Name: name, Domain: d})
			continue
		}
		if !domainsEqual(d, td) {
			p.addWarning(Warning{
				Reason:     "domain exists on target with a different definition; not altered automatically",
				ObjectName: name,
				MasterDef:  describeDomain(d),
				TargetDef:  describeDomain(td),
			})
		}
	}
}

func diffGenerators(master, target *schema.Schema, p *Plan) {
	for name, g := range master.Generators {
		if _, ok := target.Generators[name]; ok {
			continue // policy: never alter an existing generator's value
		}
		p.addChange(Change{Kind: KindGeneratorCreate, Name: name, Generator: g})
	}
}

func diffTables(master, target *schema.Schema, p *Plan) {
	for name, mt := range master.Tables {
		tt, ok := target.Tables[name]
		if !ok {
			p.addChange(Change{Kind: KindTableCreate, Name: name, TableName: name, Table: mt})
			// CREATE TABLE doesn't carry descriptions, so emit them in the
			// same plan — otherwise a freshly created table only gets its
			// master descriptions on the NEXT run (observed live: a 1628-
			// change sync left a 10-description residue).
			if mt.Description != "" {
				p.addChange(Change{Kind: KindTableDescriptionUpdate, Name: name, TableName: name, Description: mt.Description})
			}
			for _, colName := range mt.ColumnOrder {
				if mc := mt.Columns[colName]; mc.Description != "" {
					p.addChange(Change{Kind: KindColumnDescriptionUpdate, Name: colName, TableName: name, Description: mc.Description})
				}
			}
			continue
		}
		if mt.Description != tt.Description && mt.Description != "" {
			p.addChange(Change{Kind: KindTableDescriptionUpdate, Name: name, TableName: name, Description: mt.Description})
		}
		diffColumns(mt, tt, p)
	}
}

func diffGrants(master, target *schema.Schema, p *Plan) {
	for key, mg := range master.Grants {
		if _, ok := target.Grants[key]; !ok {
			p.addChange(Change{Kind: KindGrantAdd, Name: mg.ObjectName, Grant: mg})
		}
	}
}

func diffColumns(masterTable, targetTable *schema.Table, p *Plan) {
	for _, colName := range masterTable.ColumnOrder {
		mc := masterTable.Columns[colName]
		tc, ok := targetTable.Columns[colName]
		if !ok {
			p.addChange(Change{
				Kind: KindColumnAdd, Name: colName, TableName: masterTable.Name, Column: mc,
			})
			// ALTER TABLE ADD doesn't carry the description either — same
			// same-plan emission as new tables above.
			if mc.Description != "" {
				p.addChange(Change{
					Kind: KindColumnDescriptionUpdate, Name: colName, TableName: masterTable.Name, Description: mc.Description,
				})
			}
			continue
		}
		classifyColumnChange(masterTable.Name, mc, tc, targetTable.IsEmpty, p)
	}
}

// diffColumnPositions detects columns whose RDB$FIELD_POSITION on target
// doesn't match where they'd sit if the table followed master's exact
// column order — real legacy SQL (positional INSERT/SELECT without naming
// columns) depends on this order matching, not just on the columns
// existing. Only tables present on both sides are considered; a brand-new
// table (KindTableCreate) is already built in master's exact order.
//
// Desired positions are computed from the *full* master.ColumnOrder, even
// for columns target doesn't have yet: diffColumns (called earlier in
// Diff, so its changes land earlier in Plan.Changes) always emits a
// KindColumnAdd for any such column, so by the time this reposition change
// executes the column already exists — Firebird just appended it at the
// end, and this moves it to its real slot in the same run instead of
// waiting for a second Sync to notice.
func diffColumnPositions(master, target *schema.Schema, p *Plan) {
	for name, mt := range master.Tables {
		tt, ok := target.Tables[name]
		if !ok {
			continue
		}

		var finalOrder []string
		desired := make(map[string]int16, len(mt.ColumnOrder)+len(tt.ColumnOrder))
		var pos int16
		for _, colName := range mt.ColumnOrder {
			desired[colName] = pos
			finalOrder = append(finalOrder, colName)
			pos++
		}

		// Legacy columns target has but master no longer does (never
		// removed, per policy) keep their relative order, pushed after
		// every column master knows about.
		for _, colName := range tt.ColumnOrder {
			if _, ok := desired[colName]; ok {
				continue
			}
			desired[colName] = pos
			finalOrder = append(finalOrder, colName)
			pos++
		}

		for _, colName := range finalOrder {
			newPos := desired[colName]
			if tc, ok := tt.Columns[colName]; ok && tc.Position == newPos {
				continue
			}
			p.addChange(Change{
				Kind: KindColumnReposition, Name: colName, TableName: name, NewPosition: newPos,
			})
		}
	}
}

func diffIndexes(master, target *schema.Schema, p *Plan) {
	for name, mi := range master.Indexes {
		ti, ok := target.Indexes[name]
		if !ok {
			p.addChange(Change{Kind: KindIndexCreate, Name: name, TableName: mi.TableName, Index: mi})
			continue
		}
		if !stringSlicesEqual(mi.Columns, ti.Columns) || mi.Unique != ti.Unique || mi.Descending != ti.Descending {
			// An index holds no data, so a definition mismatch is fixed with
			// DROP INDEX + CREATE INDEX — same rationale as constraints and
			// views. Exception: when master's index is UNIQUE, the CREATE can
			// fail against duplicate rows already on target, which would leave
			// target with no index at all after the DROP — keep the working
			// old one and warn instead (same guardrail as PK replacement).
			if mi.Unique {
				p.addWarning(Warning{
					Reason:     "index exists on target with a different definition; master's is UNIQUE, so it is not recreated automatically (existing data could violate it)",
					TableName:  mi.TableName,
					ObjectName: name,
					MasterDef:  fmt.Sprintf("unique=%v desc=%v columns=%v", mi.Unique, mi.Descending, mi.Columns),
					TargetDef:  fmt.Sprintf("unique=%v desc=%v columns=%v", ti.Unique, ti.Descending, ti.Columns),
				})
				continue
			}
			p.addChange(Change{Kind: KindIndexRecreate, Name: name, TableName: mi.TableName, Index: mi})
		}
	}
}

// diffConstraints emits constraints of the given RDB$CONSTRAINT_TYPE values
// that target doesn't have an *exact* match for. Called once per dependency
// phase (see Diff) so PK/UNIQUE land before FOREIGN KEY, which lands before
// CHECK. diffOrphanedOrReplacedConstraints (called earlier) already dropped
// any stale version of these on target, so "no exact match" here always
// means "doesn't exist at all right now" — a plain create.
//
// PK/UNIQUE/FOREIGN KEY constraints are matched structurally (by table +
// column list, plus ref table/columns/rules for FK) rather than by name:
// Firebird auto-generates names like "INTEG_943" for unnamed constraints,
// and those counters are per-database, so the same logical constraint
// created independently on master and target will almost never share a
// name. CHECK constraints are matched by name (normally explicitly named by
// the developer) plus source text.
func diffConstraints(master, target *schema.Schema, p *Plan, types ...string) {
	wanted := make(map[string]bool, len(types))
	for _, t := range types {
		wanted[t] = true
	}

	targetPKByTable := map[string]*schema.Constraint{}
	targetUniqueByKey := map[string]*schema.Constraint{}
	targetFKByKey := map[string]*schema.Constraint{}
	for _, tc := range target.Constraints {
		switch tc.Type {
		case "PRIMARY KEY":
			targetPKByTable[tc.TableName] = tc
		case "UNIQUE":
			targetUniqueByKey[uniqueConstraintKey(tc)] = tc
		case "FOREIGN KEY":
			targetFKByKey[fkConstraintKey(tc)] = tc
		}
	}

	for name, mc := range master.Constraints {
		if !wanted[mc.Type] {
			continue
		}

		var kind ChangeKind
		switch mc.Type {
		case "PRIMARY KEY":
			if existing, ok := targetPKByTable[mc.TableName]; ok && stringSlicesEqual(existing.Columns, mc.Columns) {
				if existing.Name == mc.Name || (isSystemConstraintName(mc.Name) && isSystemConstraintName(existing.Name)) {
					continue // exact match or both auto-generated system names on same columns
				}
				p.addChange(Change{Kind: KindConstraintDrop, Name: existing.Name, TableName: mc.TableName, Constraint: existing})
			}
			// A PRIMARY KEY requires every one of its columns to be NOT
			// NULL. If the table already exists on target with one of
			// those columns still nullable, creating the PK would fail —
			// confirmed running this tool against a real production
			// database. This tool never flips NULL -> NOT NULL on an
			// existing column (see rules.go), so skip and warn instead of
			// attempting a PK that's doomed to fail.
			if missing := nullableColumnsOnTarget(target, p, mc.TableName, mc.Columns); len(missing) > 0 {
				p.addWarning(Warning{
					Reason:     "primary key requires NOT NULL columns, but target has nullable column(s) and this tool never flips NULL -> NOT NULL",
					TableName:  mc.TableName,
					ObjectName: name,
					MasterDef:  fmt.Sprintf("columns=%v", mc.Columns),
					TargetDef:  fmt.Sprintf("nullable columns=%v", missing),
				})
				continue
			}
			kind = KindConstraintAddPK

		case "UNIQUE":
			if _, ok := targetUniqueByKey[uniqueConstraintKey(mc)]; ok {
				continue
			}
			kind = KindConstraintAddUnique

		case "FOREIGN KEY":
			if _, ok := targetFKByKey[fkConstraintKey(mc)]; ok {
				continue // exact match, including ON UPDATE/DELETE rules
			}
			kind = KindConstraintAddFK
			if _, ok := target.Tables[mc.RefTableName]; !ok {
				if _, ok := master.Tables[mc.RefTableName]; !ok {
					p.addWarning(Warning{
						Reason:     "foreign key references a table that exists on neither master nor target",
						TableName:  mc.TableName,
						ObjectName: name,
					})
					continue
				}
				// Referenced table is missing on target today but master has
				// it, so it will be created earlier in this same plan run
				// (table-create phase runs before constraints) — proceed.
			}

		case "CHECK":
			if existing, ok := target.Constraints[name]; ok && existing.CheckSource == mc.CheckSource {
				continue
			}
			kind = KindConstraintAddCheck

		default:
			continue
		}

		p.addChange(Change{Kind: kind, Name: name, TableName: mc.TableName, Constraint: mc})
	}
}

// diffOrphanedOrReplacedConstraints drops any target PK/UNIQUE/FOREIGN
// KEY/CHECK constraint that no longer has an exact match on master — either
// because master genuinely removed it, or because master's version of it
// changed (different columns, different FK target/rules, different CHECK
// source). Constraints hold no data (they're rules about data already
// there), so dropping a stale one is safe; diffConstraints (called right
// after) then creates whatever master wants that target is now missing.
//
// Order matters: FK drops happen first, since an existing FK can block
// dropping the PK/UNIQUE it references; nothing depends on a PK/UNIQUE or
// CHECK the way things depend on each other's presence here, so their
// relative order doesn't matter.
func diffOrphanedOrReplacedConstraints(master, target *schema.Schema, p *Plan) {
	masterPKColumnsByTable := map[string][]string{}
	masterUniqueKeys := map[string]bool{}
	masterFKKeys := map[string]bool{}
	masterCheckSourceByName := map[string]string{}
	for _, mc := range master.Constraints {
		switch mc.Type {
		case "PRIMARY KEY":
			masterPKColumnsByTable[mc.TableName] = mc.Columns
		case "UNIQUE":
			masterUniqueKeys[uniqueConstraintKey(mc)] = true
		case "FOREIGN KEY":
			masterFKKeys[fkConstraintKey(mc)] = true
		case "CHECK":
			masterCheckSourceByName[mc.Name] = mc.CheckSource
		}
	}

	// Constraints on a table that diffOrphanedTables is about to drop whole
	// go away together with the table — emitting a separate DROP CONSTRAINT
	// for them only produces a guaranteed "Table unknown" error after the
	// table drop runs (confirmed live: 19 such cascade errors in one run).
	droppedWithTable := func(tableName string) bool {
		if _, inMaster := master.Tables[tableName]; inMaster {
			return false
		}
		_, inTarget := target.Tables[tableName]
		return inTarget
	}

	for _, tc := range target.Constraints {
		if tc.Type != "FOREIGN KEY" || droppedWithTable(tc.TableName) {
			continue
		}
		if masterFKKeys[fkConstraintKey(tc)] {
			continue
		}
		p.addChange(Change{Kind: KindConstraintDrop, Name: tc.Name, TableName: tc.TableName, Constraint: tc})
	}
	for _, tc := range target.Constraints {
		if tc.Type != "PRIMARY KEY" || droppedWithTable(tc.TableName) {
			continue
		}
		want, hasWant := masterPKColumnsByTable[tc.TableName]
		if hasWant && stringSlicesEqual(want, tc.Columns) {
			continue // exact match already
		}
		if hasWant && len(nullableColumnsOnTarget(target, p, tc.TableName, want)) > 0 {
			// The replacement PK can't be created yet (some of its columns
			// are still nullable on target, and this tool never flips
			// NULL -> NOT NULL — see diffConstraints' matching warning).
			// Dropping the stale PK now would leave the table with no PK
			// at all until a future run, which is worse than the
			// mismatched-but-present PK it has today — so leave it alone.
			continue
		}
		p.addChange(Change{Kind: KindConstraintDrop, Name: tc.Name, TableName: tc.TableName, Constraint: tc})
	}
	for _, tc := range target.Constraints {
		if tc.Type != "UNIQUE" || droppedWithTable(tc.TableName) {
			continue
		}
		if masterUniqueKeys[uniqueConstraintKey(tc)] {
			continue
		}
		p.addChange(Change{Kind: KindConstraintDrop, Name: tc.Name, TableName: tc.TableName, Constraint: tc})
	}
	for _, tc := range target.Constraints {
		if tc.Type != "CHECK" || droppedWithTable(tc.TableName) {
			continue
		}
		if src, ok := masterCheckSourceByName[tc.Name]; ok && src == tc.CheckSource {
			continue
		}
		p.addChange(Change{Kind: KindConstraintDrop, Name: tc.Name, TableName: tc.TableName, Constraint: tc})
	}
}

// nullableColumnsOnTarget returns which of columns are already present on
// target's tableName but still nullable there. A missing table (to be
// created fresh, matching master) or a missing column (to be added fresh,
// matching master) are never a problem — only an existing nullable column is.
func nullableColumnsOnTarget(target *schema.Schema, p *Plan, tableName string, columns []string) []string {
	tt, ok := target.Tables[tableName]
	if !ok {
		return nil
	}
	var nullable []string
	for _, colName := range columns {
		tc, ok := tt.Columns[colName]
		if !ok {
			continue
		}
		if !tc.NotNull {
			beingSet := false
			for _, ch := range p.Changes {
				if ch.Kind == KindColumnNullFlagSet && ch.TableName == tableName && ch.Name == colName {
					beingSet = true
					break
				}
			}
			if !beingSet {
				nullable = append(nullable, colName)
			}
		}
	}
	return nullable
}

func uniqueConstraintKey(c *schema.Constraint) string {
	return c.TableName + "|" + strings.Join(c.Columns, ",")
}

// fkConstraintKey identifies a foreign key by everything that matters for
// an exact match: source table/columns, referenced table/columns, and the
// ON UPDATE/ON DELETE rules. A same-columns FK with a different rule (e.g.
// dropping "ON UPDATE CASCADE") is a real difference — confirmed running
// this tool against a real production database — not just a rename.
func fkConstraintKey(c *schema.Constraint) string {
	return c.TableName + "|" + strings.Join(c.Columns, ",") + "|" + c.RefTableName + "|" +
		strings.Join(c.RefColumns, ",") + "|" + c.UpdateRule + "|" + c.DeleteRule
}

func diffViews(master, target *schema.Schema, p *Plan) {
	for name, mv := range master.Views {
		tv, ok := target.Views[name]
		if !ok || !viewsEqual(mv, tv) {
			p.addChange(Change{Kind: KindViewCreateOrAlter, Name: name, View: mv, ExistsOnTarget: ok})
		}
	}
}

// viewsEqual compares stored source text byte-for-byte. pkg/ddl guarantees
// this is reachable even for views whose body had to be rewritten (bare
// "SELECT *" over a table that has since gained columns): after creating
// the view with the rewritten body it patches RDB$VIEW_SOURCE back to
// master's original text. A target still carrying a rewritten source from
// an earlier version of this tool therefore gets recreated exactly once,
// which heals its stored source into the byte-identical form.
func viewsEqual(mv, tv *schema.View) bool {
	return mv.Source == tv.Source
}

func diffTriggers(master, target *schema.Schema, p *Plan) {
	for name, mt := range master.Triggers {
		tt, ok := target.Triggers[name]
		if !ok || tt.Source != mt.Source || tt.Phase != mt.Phase || tt.Event != mt.Event || tt.Sequence != mt.Sequence || tt.Active != mt.Active {
			p.addChange(Change{Kind: KindTriggerCreateOrAlter, Name: name, TableName: mt.TableName, Trigger: mt})
		}
	}
}

// diffOrphanedTriggers drops triggers that exist on target but not on
// master — same mirror-master policy as orphaned procedures and tables. A
// trigger holds no data, so the drop is safe. Triggers on a table that is
// itself being dropped as an orphan are skipped: the table drop already
// removes them, and a later DROP TRIGGER would just fail.
func diffOrphanedTriggers(master, target *schema.Schema, p *Plan) {
	for name, tt := range target.Triggers {
		if _, ok := master.Triggers[name]; ok {
			continue
		}
		if tt.TableName != "" {
			if _, tableInMaster := master.Tables[tt.TableName]; !tableInMaster {
				if _, tableInTarget := target.Tables[tt.TableName]; tableInTarget {
					continue // dropped together with its orphaned table
				}
			}
		}
		p.addChange(Change{Kind: KindTriggerDrop, Name: name, TableName: tt.TableName, Trigger: tt})
	}
}

func diffProcedures(master, target *schema.Schema, p *Plan) {
	for name, mp := range master.Procedures {
		tp, ok := target.Procedures[name]
		if !ok {
			p.addChange(Change{Kind: KindProcedureCreateOrAlter, Name: name, Procedure: mp})
			continue
		}
		if tp.Source == mp.Source && paramsEqual(mp.InputParams, tp.InputParams) && paramsEqual(mp.OutputParams, tp.OutputParams) {
			continue
		}
		p.addChange(Change{Kind: KindProcedureCreateOrAlter, Name: name, Procedure: mp})
	}
}

func diffOrphanedProcedures(master, target *schema.Schema, p *Plan) {
	for name, tp := range target.Procedures {
		if _, ok := master.Procedures[name]; !ok {
			p.addChange(Change{Kind: KindProcedureDrop, Name: name, Procedure: tp})
		}
	}
}

func diffOrphanedTables(master, target *schema.Schema, p *Plan) {
	for name, tt := range target.Tables {
		if _, ok := master.Tables[name]; !ok {
			p.addChange(Change{Kind: KindTableDrop, Name: name, TableName: name, Table: tt})
		}
	}
}

func isSystemConstraintName(name string) bool {
	return strings.HasPrefix(name, "INTEG_") || strings.HasPrefix(name, "RDB$")
}
