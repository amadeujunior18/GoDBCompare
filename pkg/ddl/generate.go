// Package ddl renders a diff.Change into Firebird 2.5 (SQL dialect 3) DDL
// statements. It is pure — no database access — and testable with
// hand-built diff.Change/schema.* fixtures.
package ddl

import (
	"fmt"

	"godbcompare/pkg/diff"
)

// Generate renders the DDL statement(s) for a single diff.Change. Most
// kinds produce exactly one statement; KindViewCreateOrAlter may produce
// two (DROP VIEW + CREATE VIEW — see view.go), and KindIndexRecreate always
// produces two (DROP INDEX + CREATE INDEX). Callers must execute
// statements in order, each as its own transaction (see pkg/apply).
func Generate(c diff.Change) ([]string, error) {
	switch c.Kind {
	case diff.KindDomainCreate:
		return []string{domainDDL(c.Domain)}, nil
	case diff.KindGeneratorCreate:
		return []string{generatorDDL(c.Generator)}, nil
	case diff.KindTableCreate:
		return []string{tableDDL(c.Table)}, nil
	case diff.KindColumnAdd:
		return []string{columnAddDDL(c.TableName, c.Column)}, nil
	case diff.KindColumnAlter:
		return []string{columnAlterDDL(c.TableName, c.Column)}, nil
	case diff.KindColumnNullFlagClear:
		return []string{columnNullFlagClearDDL(c.TableName, c.Name)}, nil
	case diff.KindColumnNullFlagSet:
		return []string{columnNullFlagSetDDL(c.TableName, c.Name)}, nil
	case diff.KindTableDescriptionUpdate:
		return []string{tableDescriptionUpdateDDL(c.TableName, c.Description)}, nil
	case diff.KindColumnDescriptionUpdate:
		return []string{columnDescriptionUpdateDDL(c.TableName, c.Name, c.Description)}, nil
	case diff.KindColumnDefaultUpdate:
		return []string{columnDefaultUpdateDDL(c.TableName, c.Name, c.Column.DefaultSource)}, nil
	case diff.KindGrantAdd:
		return []string{grantAddDDL(c.Grant)}, nil
	case diff.KindIndexCreate:
		return []string{indexCreateDDL(c.Index)}, nil
	case diff.KindIndexRecreate:
		return []string{indexDropDDL(c.Name), indexCreateDDL(c.Index)}, nil
	case diff.KindConstraintAddPK:
		return []string{constraintAddPKDDL(c.Constraint)}, nil
	case diff.KindConstraintAddUnique:
		return []string{constraintAddUniqueDDL(c.Constraint)}, nil
	case diff.KindConstraintAddFK:
		return []string{constraintAddFKDDL(c.Constraint)}, nil
	case diff.KindConstraintAddCheck:
		return []string{constraintAddCheckDDL(c.Constraint)}, nil
	case diff.KindConstraintDrop:
		return []string{constraintDropDDL(c.Constraint)}, nil
	case diff.KindViewCreateOrAlter:
		return viewDDL(c.View, c.ExistsOnTarget), nil
	case diff.KindTriggerCreateOrAlter:
		return []string{triggerDDL(c.Trigger)}, nil
	case diff.KindProcedureCreateOrAlter:
		return []string{procedureDDL(c.Procedure)}, nil
	case diff.KindProcedureDrop:
		return []string{procedureDropDDL(c.Name)}, nil
	case diff.KindTriggerDrop:
		return []string{triggerDropDDL(c.Name)}, nil
	case diff.KindTableDrop:
		return []string{tableDropDDL(c.TableName)}, nil
	case diff.KindColumnReposition:
		return columnRepositionDDL(c.TableName, c.Name, c.NewPosition), nil
	default:
		return nil, fmt.Errorf("ddl: unsupported change kind %q", c.Kind)
	}
}
