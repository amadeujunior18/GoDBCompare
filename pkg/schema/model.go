// Package schema holds an in-memory model of a Firebird database's schema
// (tables, columns, domains, generators, indexes, constraints, triggers,
// procedures and views) and the reader that populates it from RDB$* system
// tables. This model is what pkg/diff compares between a master and a
// target database.
package schema

// Schema is the full set of schema objects read from one database.
type Schema struct {
	Tables      map[string]*Table
	Domains     map[string]*Domain
	Generators  map[string]*Generator
	Indexes     map[string]*Index      // keyed by index name (unique db-wide in Firebird)
	Constraints map[string]*Constraint // keyed by constraint name (unique db-wide)
	Triggers    map[string]*Trigger
	Procedures  map[string]*Procedure
	Views       map[string]*View
	Grants      map[string]*Grant // keyed by "PRIVILEGE|OBJECT_NAME|USER_OR_ROLE"
}

// Table is a user table (RDB$RELATIONS, excluding views and system tables).
type Table struct {
	Name        string
	Description string
	Columns     map[string]*Column
	// ColumnOrder preserves RDB$FIELD_POSITION order, needed to render a
	// faithful CREATE TABLE for a brand-new table.
	ColumnOrder []string
	// IsEmpty reports whether the table currently has zero rows (checked via
	// a cheap "does any row exist" query, not a full COUNT(*)). pkg/diff
	// uses this on the target's table to decide whether an otherwise-unsafe
	// column type change can be applied automatically: with zero existing
	// rows there is no data that could be lost or become inconsistent.
	IsEmpty bool
}

// Column is one field of a table (RDB$RELATION_FIELDS joined RDB$FIELDS).
type Column struct {
	Name        string
	Description string
	Position    int16

	// NotNull and DefaultSource are the *effective* values: the
	// relation-field's own value if set, otherwise inherited from the
	// underlying domain.
	NotNull       bool
	DefaultSource string // full "DEFAULT <expr>" text as stored by Firebird, or ""

	ComputedSource string // non-empty => computed column ("COMPUTED BY (...)")

	// DomainName is the underlying RDB$FIELDS entry backing this column.
	// DomainIsSystem is true when it's an implicit per-column domain
	// (RDB$SYSTEM_FLAG=1, auto-named, not a reusable user domain).
	DomainName     string
	DomainIsSystem bool

	FieldType   int16 // RDB$FIELD_TYPE
	SubType     int16 // RDB$FIELD_SUB_TYPE
	Length      int16 // RDB$FIELD_LENGTH
	Precision   int16 // RDB$FIELD_PRECISION
	Scale       int16 // RDB$FIELD_SCALE
	CharLength  int16 // RDB$CHARACTER_LENGTH
	CharSetID   int16 // RDB$CHARACTER_SET_ID
	CollationID int16 // RDB$COLLATION_ID
}

// Grant represents a privileged grant on a database object (RDB$USER_PRIVILEGES).
type Grant struct {
	Privilege  string // "SELECT", "INSERT", "UPDATE", "DELETE", "EXECUTE"
	ObjectName string
	UserOrRole string
}

// Domain is a user-defined domain (RDB$FIELDS entry not starting with "RDB$").
type Domain struct {
	Name string

	FieldType   int16
	SubType     int16
	Length      int16
	Precision   int16
	Scale       int16
	CharLength  int16
	CharSetID   int16
	CollationID int16

	NotNull          bool
	DefaultSource    string
	ValidationSource string // CHECK clause source, or ""
	ComputedSource   string
}

// Generator is a sequence (RDB$GENERATORS). Only its existence is tracked —
// per policy this tool never alters the value of an existing generator, so
// the current value is not read.
type Generator struct {
	Name string
}

// Index is a plain index (RDB$INDICES), excluding indexes that back a
// PRIMARY KEY/UNIQUE/FOREIGN KEY constraint — those are implicitly created
// when the constraint itself is created, and are modeled as part of
// Constraint instead.
type Index struct {
	Name       string
	TableName  string
	Unique     bool
	Descending bool
	Columns    []string // ordered by RDB$FIELD_POSITION
	Expression string   // non-empty => expression index ("COMPUTED BY (...)")
}

// Constraint is a PRIMARY KEY, UNIQUE, FOREIGN KEY or CHECK constraint
// (RDB$RELATION_CONSTRAINTS). Type holds the raw RDB$CONSTRAINT_TYPE text.
type Constraint struct {
	Name      string
	TableName string
	Type      string   // "PRIMARY KEY" | "UNIQUE" | "FOREIGN KEY" | "CHECK"
	Columns   []string // PK/UNIQUE/FOREIGN KEY's own column list

	// FOREIGN KEY only:
	RefTableName string
	RefColumns   []string
	UpdateRule   string
	DeleteRule   string

	// CHECK only: the enforcing system trigger's source, which for a plain
	// CHECK constraint is verbatim "CHECK (<expression>)".
	CheckSource string
}

// Trigger is a table-bound trigger (RDB$TRIGGERS; database-level triggers,
// which have a null RDB$RELATION_NAME, are out of scope).
type Trigger struct {
	Name      string
	TableName string
	Active    bool
	Sequence  int16
	RawType   int16 // raw RDB$TRIGGER_TYPE, kept for diffing/debugging

	// Phase/Event are only populated when RawType decodes to a single event
	// (the classic 1..6 encoding: BEFORE/AFTER x INSERT/UPDATE/DELETE).
	Phase string // "BEFORE" | "AFTER" | "" if MultiEvent
	Event string // "INSERT" | "UPDATE" | "DELETE" | "" if MultiEvent

	// MultiEvent is true when the trigger fires on more than one event
	// (e.g. "BEFORE INSERT OR UPDATE"). Firebird packs this case using a
	// separate bit-scheme this tool does not decode — see decodeTriggerType
	// in triggers.go for why guessing here is deliberately avoided. Callers
	// must treat MultiEvent triggers as unsupported for DDL generation.
	MultiEvent bool

	Source string // body text (RDB$TRIGGER_SOURCE), starting at "AS"
}

// Procedure is a stored procedure (RDB$PROCEDURES + RDB$PROCEDURE_PARAMETERS).
type Procedure struct {
	Name         string
	Source       string // body text (RDB$PROCEDURE_SOURCE), the part after AS
	InputParams  []Parameter
	OutputParams []Parameter
}

// Parameter is one input or output parameter of a stored procedure.
type Parameter struct {
	Name       string
	Position   int16
	FieldType  int16
	SubType    int16
	Length     int16
	Precision  int16
	Scale      int16
	CharLength int16
	CharSetID  int16
}

// View is a view (RDB$RELATIONS where RDB$VIEW_BLR is not null).
type View struct {
	Name    string
	Columns []string // ordered by RDB$FIELD_POSITION
	Source  string   // body text (RDB$VIEW_SOURCE), the "SELECT ..." after AS

	// ColumnDetail carries, per Columns entry, where that view column comes
	// from in the view's own FROM clause — used to qualify the projection
	// when rewriting a bare "SELECT *" (see RewrittenSource). May be nil
	// (hand-built fixtures); RewrittenSource then falls back to unqualified
	// column names.
	ColumnDetail []ViewColumn
}

// ViewColumn describes one view column's origin: BaseField is the column
// name in the underlying relation (RDB$BASE_FIELD) and Context is the
// FROM-clause context it resolves through (RDB$VIEW_CONTEXT joined to
// RDB$VIEW_RELATIONS.RDB$CONTEXT_NAME — the table name or alias as written
// in the view's FROM clause).
type ViewColumn struct {
	Name      string
	BaseField string
	Context   string
}
