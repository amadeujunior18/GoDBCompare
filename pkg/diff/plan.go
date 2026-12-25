// Package diff compares two in-memory schema.Schema values (master and
// target) and produces an additive Plan: changes safe to apply to target,
// plus warnings for anything ambiguous or risky that is deliberately left
// untouched. This package never touches a live database — it is pure and
// unit-testable with hand-built schema.Schema fixtures.
package diff

import "godbcompare/pkg/schema"

// ChangeKind identifies what kind of DDL a Change will eventually render to
// (see pkg/ddl). The ordering of these constants has no meaning; the order
// changes are *applied* in comes from the order Diff appends them to
// Plan.Changes (see differ.go).
type ChangeKind string

const (
	KindDomainCreate            ChangeKind = "domain_create"
	KindGeneratorCreate         ChangeKind = "generator_create"
	KindTableCreate             ChangeKind = "table_create"
	KindColumnAdd               ChangeKind = "column_add"
	KindColumnAlter             ChangeKind = "column_alter" // safe widen only
	KindColumnNullFlagClear     ChangeKind = "column_null_flag_clear"
	KindColumnNullFlagSet       ChangeKind = "column_null_flag_set"
	KindTableDescriptionUpdate  ChangeKind = "table_description_update"
	KindColumnDescriptionUpdate ChangeKind = "column_description_update"
	KindColumnDefaultUpdate     ChangeKind = "column_default_update"
	KindGrantAdd                ChangeKind = "grant_add"
	KindIndexCreate             ChangeKind = "index_create"
	KindIndexRecreate           ChangeKind = "index_recreate" // DROP INDEX + CREATE INDEX (definition mismatch, non-unique only)
	KindConstraintAddPK         ChangeKind = "constraint_add_pk"
	KindConstraintAddUnique     ChangeKind = "constraint_add_unique"
	KindConstraintAddFK         ChangeKind = "constraint_add_fk"
	KindConstraintAddCheck      ChangeKind = "constraint_add_check"
	KindViewCreateOrAlter       ChangeKind = "view_create_or_alter"
	KindTriggerCreateOrAlter    ChangeKind = "trigger_create_or_alter"
	KindProcedureCreateOrAlter  ChangeKind = "procedure_create_or_alter"
	KindColumnReposition        ChangeKind = "column_reposition"
	KindConstraintDrop          ChangeKind = "constraint_drop"
	KindProcedureDrop           ChangeKind = "procedure_drop"
	KindTriggerDrop             ChangeKind = "trigger_drop"
	KindTableDrop               ChangeKind = "table_drop"
)

// Change is one additive DDL operation to apply to the target database.
// Exactly one of the object-pointer fields is populated, matching Kind.
type Change struct {
	Kind ChangeKind

	Name        string // the object's own name
	TableName   string // owning table name, where applicable
	Description string // new description text for table/column description updates

	// ExistsOnTarget is true when an object of this name already exists on
	// target (currently only set/used for KindViewCreateOrAlter): views
	// hold no data, so pkg/ddl is allowed to render this as DROP VIEW +
	// CREATE VIEW rather than CREATE OR ALTER VIEW, which sidesteps a real
	// Firebird limitation where altering a view in place can be stricter
	// about column-list/SELECT compatibility than a fresh CREATE is.
	ExistsOnTarget bool

	// NewPosition is the desired RDB$FIELD_POSITION for Name's column on
	// TableName (KindColumnReposition only) — see rules around
	// diffColumnPositions in differ.go for how it's computed.
	NewPosition int16

	Table      *schema.Table
	Column     *schema.Column
	Domain     *schema.Domain
	Generator  *schema.Generator
	Index      *schema.Index
	Constraint *schema.Constraint
	Trigger    *schema.Trigger
	Procedure  *schema.Procedure
	View       *schema.View
	Grant      *schema.Grant
}

// Warning records an object or property difference between master and
// target that this tool deliberately does not attempt to fix (never-drop,
// skip-on-ambiguity policy — see the project's plan doc).
type Warning struct {
	Reason     string
	TableName  string
	ObjectName string
	MasterDef  string
	TargetDef  string
}

// Plan is the result of Diff: an ordered list of additive changes plus a
// list of skipped/ambiguous items that were not touched.
type Plan struct {
	Changes  []Change
	Warnings []Warning
}

func (p *Plan) addChange(c Change) {
	p.Changes = append(p.Changes, c)
}

func (p *Plan) addWarning(w Warning) {
	p.Warnings = append(p.Warnings, w)
}
