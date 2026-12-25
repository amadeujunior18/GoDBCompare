package diff

import (
	"fmt"
	"strings"

	"godbcompare/pkg/schema"
)

// Diff compares master against target using the default DropPolicyMirrorMaster.
func Diff(master, target *schema.Schema) *Plan {
	return DiffWithOptions(master, target, Options{DropPolicy: DropPolicyMirrorMaster})
}

// DiffWithOptions compares master against target in deterministic dependency
// order according to opts.
func DiffWithOptions(master, target *schema.Schema, opts Options) *Plan {
	p := &Plan{filter: opts.ObjectFilter}

	// Phase 1: Global prerequisites (roles, external functions, domains, sequences, exceptions).
	diffRoles(master, target, p)
	diffUDFs(master, target, p)
	diffDomains(master, target, p)
	diffGenerators(master, target, p)
	diffExceptions(master, target, p)

	// Phase 2: Stale/replaced constraints and orphan teardowns in reverse
	// dependency order (FKs and dependents first, base tables and globals last).
	tablesBeingDropped := plannedOrphanTableDrops(master, target, opts.DropPolicy)
	if opts.DropPolicy != DropPolicyAdditiveOnly {
		diffOrphanedGrants(master, target, tablesBeingDropped, p)
	}
	diffOrphanedOrReplacedConstraints(master, target, opts.DropPolicy, tablesBeingDropped, p)
	if opts.DropPolicy != DropPolicyAdditiveOnly {
		diffOrphanedTriggers(master, target, tablesBeingDropped, p)
		diffOrphanedViews(master, target, p)
		diffOrphanedProcedures(master, target, p)
		diffOrphanedIndexes(master, target, tablesBeingDropped, p)
		diffOrphanedTables(master, target, opts.DropPolicy, p)
		diffOrphanedExceptions(master, target, p)
		diffOrphanedUDFs(master, target, p)
		diffOrphanedRoles(master, target, p)
	}

	// Phase 3: Tables, columns, column positions, indexes and constraints.
	diffTables(master, target, p)
	diffColumnPositions(master, target, p)
	diffIndexes(master, target, p)
	diffConstraints(master, target, p, "PRIMARY KEY", "UNIQUE")
	diffConstraints(master, target, p, "FOREIGN KEY")
	diffConstraints(master, target, p, "CHECK")

	// Phase 4: Programmable objects (procedures before views/triggers) and grants.
	diffProcedures(master, target, p)
	diffViews(master, target, p)
	diffTriggers(master, target, p)
	diffGrants(master, target, p)

	return p
}

func plannedOrphanTableDrops(master, target *schema.Schema, policy DropPolicy) map[string]bool {
	dropped := map[string]bool{}
	if policy == DropPolicyAdditiveOnly {
		return dropped
	}
	for _, name := range sortedKeys(target.Tables) {
		if _, inMaster := master.Tables[name]; inMaster {
			continue
		}
		tt := target.Tables[name]
		if policy == DropPolicyMirrorSafe && !tt.IsEmpty {
			continue
		}
		dropped[name] = true
	}
	return dropped
}

func diffRoles(master, target *schema.Schema, p *Plan) {
	for _, name := range sortedKeys(master.Roles) {
		if _, ok := target.Roles[name]; !ok {
			p.addChange(Change{Kind: KindRoleCreate, Name: name, Role: master.Roles[name]})
		}
	}
}

func diffOrphanedRoles(master, target *schema.Schema, p *Plan) {
	for _, name := range sortedKeys(target.Roles) {
		if _, ok := master.Roles[name]; !ok {
			p.addChange(Change{Kind: KindRoleDrop, Name: name, Role: target.Roles[name]})
		}
	}
}

func diffUDFs(master, target *schema.Schema, p *Plan) {
	for _, name := range sortedKeys(master.UDFs) {
		mu := master.UDFs[name]
		tu, ok := target.UDFs[name]
		if !ok {
			p.addChange(Change{Kind: KindUDFCreate, Name: name, UDF: mu})
			continue
		}
		if !udfsEqual(mu, tu) {
			p.addWarning(Warning{
				Reason:     "external function (UDF) exists on target with a different signature/entrypoint; not altered automatically",
				ObjectName: name,
				MasterDef:  fmt.Sprintf("module=%q entry=%q args=%d", mu.ModuleName, mu.EntryPoint, len(mu.Arguments)),
				TargetDef:  fmt.Sprintf("module=%q entry=%q args=%d", tu.ModuleName, tu.EntryPoint, len(tu.Arguments)),
			})
		}
	}
}

func diffOrphanedUDFs(master, target *schema.Schema, p *Plan) {
	for _, name := range sortedKeys(target.UDFs) {
		if _, ok := master.UDFs[name]; !ok {
			p.addChange(Change{Kind: KindUDFDrop, Name: name, UDF: target.UDFs[name]})
		}
	}
}

func diffExceptions(master, target *schema.Schema, p *Plan) {
	for _, name := range sortedKeys(master.Exceptions) {
		me := master.Exceptions[name]
		te, ok := target.Exceptions[name]
		if !ok || te.Message != me.Message {
			p.addChange(Change{Kind: KindExceptionCreateOrAlter, Name: name, Exception: me, ExistsOnTarget: ok})
		}
	}
}

func diffOrphanedExceptions(master, target *schema.Schema, p *Plan) {
	for _, name := range sortedKeys(target.Exceptions) {
		if _, ok := master.Exceptions[name]; !ok {
			p.addChange(Change{Kind: KindExceptionDrop, Name: name, Exception: target.Exceptions[name]})
		}
	}
}

func diffDomains(master, target *schema.Schema, p *Plan) {
	for _, name := range sortedKeys(master.Domains) {
		d := master.Domains[name]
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
	for _, name := range sortedKeys(master.Generators) {
		if _, ok := target.Generators[name]; ok {
			continue
		}
		p.addChange(Change{Kind: KindGeneratorCreate, Name: name, Generator: master.Generators[name]})
	}
}

func diffTables(master, target *schema.Schema, p *Plan) {
	for _, name := range sortedKeys(master.Tables) {
		mt := master.Tables[name]
		tt, ok := target.Tables[name]
		if !ok {
			p.addChange(Change{Kind: KindTableCreate, Name: name, TableName: name, Table: mt})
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
		if mt.Description != tt.Description {
			p.addChange(Change{Kind: KindTableDescriptionUpdate, Name: name, TableName: name, Description: mt.Description})
		}
		diffColumns(mt, tt, p)
	}
}

func diffGrants(master, target *schema.Schema, p *Plan) {
	for _, key := range sortedKeys(master.Grants) {
		mg := master.Grants[key]
		if _, ok := target.Grants[key]; !ok {
			p.addChange(Change{Kind: KindGrantAdd, Name: mg.ObjectName, Grant: mg})
		}
	}
}

func diffOrphanedGrants(master, target *schema.Schema, droppedTables map[string]bool, p *Plan) {
	for _, key := range sortedKeys(target.Grants) {
		if _, ok := master.Grants[key]; ok {
			continue
		}
		tg := target.Grants[key]
		// Grants on objects being dropped whole go away with the object itself.
		if droppedTables[tg.ObjectName] {
			continue
		}
		if _, inTargetViews := target.Views[tg.ObjectName]; inTargetViews {
			if _, inMasterViews := master.Views[tg.ObjectName]; !inMasterViews {
				continue
			}
		}
		if _, inTargetProcs := target.Procedures[tg.ObjectName]; inTargetProcs {
			if _, inMasterProcs := master.Procedures[tg.ObjectName]; !inMasterProcs {
				continue
			}
		}
		if tg.Privilege == "MEMBER OF" {
			if _, inTargetRoles := target.Roles[tg.ObjectName]; inTargetRoles {
				if _, inMasterRoles := master.Roles[tg.ObjectName]; !inMasterRoles {
					continue
				}
			}
		}
		p.addChange(Change{Kind: KindGrantRevoke, Name: tg.ObjectName, Grant: tg})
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

func diffColumnPositions(master, target *schema.Schema, p *Plan) {
	for _, name := range sortedKeys(master.Tables) {
		mt := master.Tables[name]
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
	for _, name := range sortedKeys(master.Indexes) {
		mi := master.Indexes[name]
		ti, ok := target.Indexes[name]
		if !ok {
			p.addChange(Change{Kind: KindIndexCreate, Name: name, TableName: mi.TableName, Index: mi})
			continue
		}
		if !stringSlicesEqual(mi.Columns, ti.Columns) || mi.Unique != ti.Unique ||
			mi.Descending != ti.Descending || mi.Expression != ti.Expression {
			if mi.Unique {
				p.addWarning(Warning{
					Reason:     "index exists on target with a different definition; master's is UNIQUE, so it is not recreated automatically (existing data could violate it)",
					TableName:  mi.TableName,
					ObjectName: name,
					MasterDef:  fmt.Sprintf("unique=%v desc=%v columns=%v expr=%q", mi.Unique, mi.Descending, mi.Columns, mi.Expression),
					TargetDef:  fmt.Sprintf("unique=%v desc=%v columns=%v expr=%q", ti.Unique, ti.Descending, ti.Columns, ti.Expression),
				})
				continue
			}
			p.addChange(Change{Kind: KindIndexRecreate, Name: name, TableName: mi.TableName, Index: mi})
		}
	}
}

func diffOrphanedIndexes(master, target *schema.Schema, droppedTables map[string]bool, p *Plan) {
	for _, name := range sortedKeys(target.Indexes) {
		if _, ok := master.Indexes[name]; ok {
			continue
		}
		ti := target.Indexes[name]
		if droppedTables[ti.TableName] {
			continue
		}
		p.addChange(Change{Kind: KindIndexDrop, Name: name, TableName: ti.TableName, Index: ti})
	}
}

func diffConstraints(master, target *schema.Schema, p *Plan, types ...string) {
	wanted := make(map[string]bool, len(types))
	for _, t := range types {
		wanted[t] = true
	}

	targetPKByTable := map[string]*schema.Constraint{}
	targetUniqueByKey := map[string]*schema.Constraint{}
	targetFKByKey := map[string]*schema.Constraint{}
	for _, tName := range sortedKeys(target.Constraints) {
		tc := target.Constraints[tName]
		switch tc.Type {
		case "PRIMARY KEY":
			targetPKByTable[tc.TableName] = tc
		case "UNIQUE":
			targetUniqueByKey[uniqueConstraintKey(tc)] = tc
		case "FOREIGN KEY":
			targetFKByKey[fkConstraintKey(tc)] = tc
		}
	}

	for _, name := range sortedKeys(master.Constraints) {
		mc := master.Constraints[name]
		if !wanted[mc.Type] {
			continue
		}

		var kind ChangeKind
		switch mc.Type {
		case "PRIMARY KEY":
			if existing, ok := targetPKByTable[mc.TableName]; ok && stringSlicesEqual(existing.Columns, mc.Columns) {
				if existing.Name == mc.Name || (isSystemConstraintName(mc.Name) && isSystemConstraintName(existing.Name)) {
					continue
				}
				if missing := nullableColumnsForPK(master, target, mc.TableName, mc.Columns); len(missing) > 0 {
					p.addWarning(Warning{
						Reason:     "primary key requires NOT NULL columns, but target has nullable column(s) that cannot be flipped safely",
						TableName:  mc.TableName,
						ObjectName: name,
						MasterDef:  fmt.Sprintf("columns=%v", mc.Columns),
						TargetDef:  fmt.Sprintf("nullable columns=%v", missing),
					})
					continue
				}
				p.addChange(Change{Kind: KindConstraintDrop, Name: existing.Name, TableName: mc.TableName, Constraint: existing})
			} else if missing := nullableColumnsForPK(master, target, mc.TableName, mc.Columns); len(missing) > 0 {
				p.addWarning(Warning{
					Reason:     "primary key requires NOT NULL columns, but target has nullable column(s) that cannot be flipped safely",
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
				continue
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

func diffOrphanedOrReplacedConstraints(master, target *schema.Schema, policy DropPolicy, droppedTables map[string]bool, p *Plan) {
	masterPKColumnsByTable := map[string][]string{}
	masterUniqueKeys := map[string]bool{}
	masterFKKeys := map[string]bool{}
	masterHasFKOnTableCols := map[string]bool{}
	masterHasUniqueOnTable := map[string]bool{}
	masterCheckSourceByName := map[string]string{}

	for _, name := range sortedKeys(master.Constraints) {
		mc := master.Constraints[name]
		switch mc.Type {
		case "PRIMARY KEY":
			masterPKColumnsByTable[mc.TableName] = mc.Columns
		case "UNIQUE":
			masterUniqueKeys[uniqueConstraintKey(mc)] = true
			masterHasUniqueOnTable[mc.TableName] = true
		case "FOREIGN KEY":
			masterFKKeys[fkConstraintKey(mc)] = true
			masterHasFKOnTableCols[mc.TableName+"|"+strings.Join(mc.Columns, ",")] = true
		case "CHECK":
			masterCheckSourceByName[mc.Name] = mc.CheckSource
		}
	}

	targetKeys := sortedKeys(target.Constraints)

	// 1. FOREIGN KEY drops first (can unblock PK/UNIQUE drops and cross-table orphan table drops).
	for _, name := range targetKeys {
		tc := target.Constraints[name]
		if tc.Type != "FOREIGN KEY" {
			continue
		}
		// If the owning table is being dropped, we skip its internal constraints,
		// EXCEPT cross-table FKs pointing to another table being dropped (dropping
		// the FK first breaks mutual or reverse-ordered FK dependencies between orphan tables).
		if droppedTables[tc.TableName] {
			if !(droppedTables[tc.RefTableName] && tc.RefTableName != tc.TableName) {
				continue
			}
		}
		if masterFKKeys[fkConstraintKey(tc)] {
			continue
		}
		isReplacement := masterHasFKOnTableCols[tc.TableName+"|"+strings.Join(tc.Columns, ",")]
		if policy == DropPolicyAdditiveOnly && !isReplacement {
			continue
		}
		p.addChange(Change{Kind: KindConstraintDrop, Name: tc.Name, TableName: tc.TableName, Constraint: tc})
	}

	// 2. PRIMARY KEY drops.
	for _, name := range targetKeys {
		tc := target.Constraints[name]
		if tc.Type != "PRIMARY KEY" || droppedTables[tc.TableName] {
			continue
		}
		want, hasWant := masterPKColumnsByTable[tc.TableName]
		if hasWant && stringSlicesEqual(want, tc.Columns) {
			continue
		}
		if !hasWant && policy == DropPolicyAdditiveOnly {
			continue
		}
		if hasWant && len(nullableColumnsForPK(master, target, tc.TableName, want)) > 0 {
			continue
		}
		p.addChange(Change{Kind: KindConstraintDrop, Name: tc.Name, TableName: tc.TableName, Constraint: tc})
	}

	// 3. UNIQUE drops.
	for _, name := range targetKeys {
		tc := target.Constraints[name]
		if tc.Type != "UNIQUE" || droppedTables[tc.TableName] {
			continue
		}
		if masterUniqueKeys[uniqueConstraintKey(tc)] {
			continue
		}
		if policy == DropPolicyAdditiveOnly && !masterHasUniqueOnTable[tc.TableName] {
			continue
		}
		p.addChange(Change{Kind: KindConstraintDrop, Name: tc.Name, TableName: tc.TableName, Constraint: tc})
	}

	// 4. CHECK drops.
	for _, name := range targetKeys {
		tc := target.Constraints[name]
		if tc.Type != "CHECK" || droppedTables[tc.TableName] {
			continue
		}
		src, hasMaster := masterCheckSourceByName[tc.Name]
		if hasMaster && src == tc.CheckSource {
			continue
		}
		if !hasMaster && policy == DropPolicyAdditiveOnly {
			continue
		}
		p.addChange(Change{Kind: KindConstraintDrop, Name: tc.Name, TableName: tc.TableName, Constraint: tc})
	}
}

// nullableColumnsForPK determines whether any of columns on tableName will
// still be nullable by the time PK creation runs. Because diffOrphanedOrReplacedConstraints
// runs before diffTables, we inspect master's column definition directly to
// predict whether diffColumns will emit KindColumnNullFlagSet for that column.
func nullableColumnsForPK(master, target *schema.Schema, tableName string, columns []string) []string {
	tt, ok := target.Tables[tableName]
	if !ok {
		return nil
	}
	mt := master.Tables[tableName]
	inMasterOrder := map[string]bool{}
	if mt != nil {
		for _, col := range mt.ColumnOrder {
			inMasterOrder[col] = true
		}
	}

	var nullable []string
	for _, colName := range columns {
		tc, ok := tt.Columns[colName]
		if !ok || tc.NotNull {
			continue
		}
		willBeSetNotNull := false
		if mt != nil && inMasterOrder[colName] {
			if mc, exists := mt.Columns[colName]; exists && mc.NotNull && mc.ComputedSource == "" && tc.ComputedSource == "" {
				if tt.IsEmpty || !tc.HasNulls {
					willBeSetNotNull = true
				}
			}
		}
		if !willBeSetNotNull {
			nullable = append(nullable, colName)
		}
	}
	return nullable
}

func uniqueConstraintKey(c *schema.Constraint) string {
	return c.TableName + "|" + strings.Join(c.Columns, ",")
}

func fkConstraintKey(c *schema.Constraint) string {
	return c.TableName + "|" + strings.Join(c.Columns, ",") + "|" + c.RefTableName + "|" +
		strings.Join(c.RefColumns, ",") + "|" + c.UpdateRule + "|" + c.DeleteRule
}

func diffViews(master, target *schema.Schema, p *Plan) {
	for _, name := range sortedKeys(master.Views) {
		mv := master.Views[name]
		tv, ok := target.Views[name]
		if !ok || !viewsEqual(mv, tv) {
			p.addChange(Change{Kind: KindViewCreateOrAlter, Name: name, View: mv, ExistsOnTarget: ok})
		}
	}
}

func diffOrphanedViews(master, target *schema.Schema, p *Plan) {
	for _, name := range sortedKeys(target.Views) {
		if _, ok := master.Views[name]; !ok {
			p.addChange(Change{Kind: KindViewDrop, Name: name, View: target.Views[name]})
		}
	}
}

func viewsEqual(mv, tv *schema.View) bool {
	return mv.Source == tv.Source
}

func diffTriggers(master, target *schema.Schema, p *Plan) {
	for _, name := range sortedKeys(master.Triggers) {
		mt := master.Triggers[name]
		if mt.Phase == "" && mt.Event == "" && mt.RawType != 0 {
			p.addWarning(Warning{
				Reason:     fmt.Sprintf("trigger uses unsupported RDB$TRIGGER_TYPE=%d; skipped to avoid invalid DDL", mt.RawType),
				TableName:  mt.TableName,
				ObjectName: name,
			})
			continue
		}
		tt, ok := target.Triggers[name]
		if !ok || tt.Source != mt.Source || tt.Phase != mt.Phase || tt.Event != mt.Event || tt.Sequence != mt.Sequence || tt.Active != mt.Active {
			p.addChange(Change{Kind: KindTriggerCreateOrAlter, Name: name, TableName: mt.TableName, Trigger: mt})
		}
	}
}

func diffOrphanedTriggers(master, target *schema.Schema, droppedTables map[string]bool, p *Plan) {
	for _, name := range sortedKeys(target.Triggers) {
		if _, ok := master.Triggers[name]; ok {
			continue
		}
		tt := target.Triggers[name]
		if tt.TableName != "" && droppedTables[tt.TableName] {
			continue
		}
		p.addChange(Change{Kind: KindTriggerDrop, Name: name, TableName: tt.TableName, Trigger: tt})
	}
}

func diffProcedures(master, target *schema.Schema, p *Plan) {
	for _, name := range sortedKeys(master.Procedures) {
		mp := master.Procedures[name]
		tp, ok := target.Procedures[name]
		if !ok {
			p.addChange(Change{Kind: KindProcedureCreateOrAlter, Name: name, Procedure: mp})
			continue
		}
		if tp.Source == mp.Source && paramsEqual(mp.InputParams, tp.InputParams) && paramsEqual(mp.OutputParams, tp.OutputParams) {
			continue
		}
		p.addChange(Change{Kind: KindProcedureCreateOrAlter, Name: name, Procedure: mp, ExistsOnTarget: true})
	}
}

func diffOrphanedProcedures(master, target *schema.Schema, p *Plan) {
	for _, name := range sortedKeys(target.Procedures) {
		if _, ok := master.Procedures[name]; !ok {
			p.addChange(Change{Kind: KindProcedureDrop, Name: name, Procedure: target.Procedures[name]})
		}
	}
}

func diffOrphanedTables(master, target *schema.Schema, policy DropPolicy, p *Plan) {
	for _, name := range sortedKeys(target.Tables) {
		if _, ok := master.Tables[name]; ok {
			continue
		}
		tt := target.Tables[name]
		if policy == DropPolicyMirrorSafe && !tt.IsEmpty {
			p.addWarning(Warning{
				Reason:     "orphaned table on target contains rows; skipped under MirrorSafe policy",
				TableName:  name,
				ObjectName: name,
			})
			continue
		}
		p.addChange(Change{Kind: KindTableDrop, Name: name, TableName: name, Table: tt})
	}
}

func isSystemConstraintName(name string) bool {
	return strings.HasPrefix(name, "INTEG_") || strings.HasPrefix(name, "RDB$")
}
