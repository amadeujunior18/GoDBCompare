// Package diff compares two in-memory schema.Schema values (master and
// target) and produces a deterministic Plan of DDL changes ordered by
// object dependencies, plus warnings for risky or unsupported differences.
// This package never touches a live database.
package diff

import "godbcompare/pkg/schema"

// DropPolicy controls how objects present on target but absent from master
// (orphans) are handled during schema comparison.
type DropPolicy int

const (
	// DropPolicyMirrorMaster (the default zero value) mirrors master faithfully,
	// dropping orphaned objects including orphaned tables even when they have rows.
	DropPolicyMirrorMaster DropPolicy = iota

	// DropPolicyMirrorSafe drops stateless orphaned objects (views, triggers,
	// procedures, indexes, constraints, exceptions, UDFs, roles, grants) and
	// drops orphaned tables ONLY when they have zero rows (emitting a Warning
	// for non-empty orphaned tables).
	DropPolicyMirrorSafe

	// DropPolicyAdditiveOnly never drops orphaned objects or revokes grants;
	// it only creates missing objects and updates existing ones to match master.
	DropPolicyAdditiveOnly
)

// Options configures DiffWithOptions. Its zero value uses DropPolicyMirrorMaster
// with no object filter.
type Options struct {
	DropPolicy DropPolicy

	// ObjectFilter, when non-nil, is called for every candidate Change.
	// Returning false excludes that change from the resulting Plan.
	ObjectFilter func(c Change) bool
}

// ChangeKind identifies what kind of DDL a Change renders to (see pkg/ddl).
type ChangeKind string

const (
	KindRoleCreate              ChangeKind = "role_create"
	KindRoleDrop                ChangeKind = "role_drop"
	KindUDFCreate               ChangeKind = "udf_create"
	KindUDFDrop                 ChangeKind = "udf_drop"
	KindDomainCreate            ChangeKind = "domain_create"
	KindGeneratorCreate         ChangeKind = "generator_create"
	KindExceptionCreateOrAlter  ChangeKind = "exception_create_or_alter"
	KindExceptionDrop           ChangeKind = "exception_drop"
	KindTableCreate             ChangeKind = "table_create"
	KindTableDrop               ChangeKind = "table_drop"
	KindColumnAdd               ChangeKind = "column_add"
	KindColumnAlter             ChangeKind = "column_alter"
	KindColumnComputedAlter     ChangeKind = "column_computed_alter"
	KindColumnNullFlagClear     ChangeKind = "column_null_flag_clear"
	KindColumnNullFlagSet       ChangeKind = "column_null_flag_set"
	KindTableDescriptionUpdate  ChangeKind = "table_description_update"
	KindColumnDescriptionUpdate ChangeKind = "column_description_update"
	KindColumnDefaultUpdate     ChangeKind = "column_default_update"
	KindColumnReposition        ChangeKind = "column_reposition"
	KindIndexCreate             ChangeKind = "index_create"
	KindIndexRecreate           ChangeKind = "index_recreate"
	KindIndexDrop               ChangeKind = "index_drop"
	KindConstraintAddPK         ChangeKind = "constraint_add_pk"
	KindConstraintAddUnique     ChangeKind = "constraint_add_unique"
	KindConstraintAddFK         ChangeKind = "constraint_add_fk"
	KindConstraintAddCheck      ChangeKind = "constraint_add_check"
	KindConstraintDrop          ChangeKind = "constraint_drop"
	KindViewCreateOrAlter       ChangeKind = "view_create_or_alter"
	KindViewDrop                ChangeKind = "view_drop"
	KindTriggerCreateOrAlter    ChangeKind = "trigger_create_or_alter"
	KindTriggerDrop             ChangeKind = "trigger_drop"
	KindProcedureCreateOrAlter  ChangeKind = "procedure_create_or_alter"
	KindProcedureDrop           ChangeKind = "procedure_drop"
	KindGrantAdd                ChangeKind = "grant_add"
	KindGrantRevoke             ChangeKind = "grant_revoke"
)

// IsOrphanDrop reports whether Kind drops an orphaned object from target.
func (k ChangeKind) IsOrphanDrop() bool {
	switch k {
	case KindTableDrop, KindProcedureDrop, KindTriggerDrop, KindViewDrop,
		KindIndexDrop, KindExceptionDrop, KindUDFDrop, KindRoleDrop:
		return true
	default:
		return false
	}
}

// Change is one DDL operation to apply to the target database.
type Change struct {
	Kind ChangeKind

	Name        string // the object's own name
	TableName   string // owning table name, where applicable
	Description string // new description text ("" clears to NULL)

	// ExistsOnTarget is true when an object of this name already exists on target.
	ExistsOnTarget bool

	// NewPosition is the desired RDB$FIELD_POSITION for KindColumnReposition.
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
	UDF        *schema.UDF
	Exception  *schema.Exception
	Role       *schema.Role
}

// Warning records an object or property difference between master and target
// that was deliberately skipped to prevent data loss or engine errors.
type Warning struct {
	Reason     string
	TableName  string
	ObjectName string
	MasterDef  string
	TargetDef  string
}

// Plan is the result of Diff: an ordered list of changes plus skipped warnings.
type Plan struct {
	Changes  []Change
	Warnings []Warning
	filter   func(Change) bool
}

func (p *Plan) addChange(c Change) {
	if p.filter != nil && !p.filter(c) {
		return
	}
	p.Changes = append(p.Changes, c)
}

func (p *Plan) addWarning(w Warning) {
	p.Warnings = append(p.Warnings, w)
}
