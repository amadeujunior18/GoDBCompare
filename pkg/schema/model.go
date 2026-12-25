// Package schema holds an in-memory model of a Firebird 2.5 database's schema
// (tables, columns, domains, generators, indexes, constraints, triggers,
// procedures, views, grants, UDFs, exceptions and roles) and the batch catalog
// reader that populates it from RDB$* system tables.
package schema

import "fmt"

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
	Grants      map[string]*Grant // keyed by Grant.Key()
	UDFs        map[string]*UDF
	Exceptions  map[string]*Exception
	Roles       map[string]*Role
}

// NewSchema allocates an empty Schema with all maps initialized.
func NewSchema() *Schema {
	return &Schema{
		Tables:      map[string]*Table{},
		Domains:     map[string]*Domain{},
		Generators:  map[string]*Generator{},
		Indexes:     map[string]*Index{},
		Constraints: map[string]*Constraint{},
		Triggers:    map[string]*Trigger{},
		Procedures:  map[string]*Procedure{},
		Views:       map[string]*View{},
		Grants:      map[string]*Grant{},
		UDFs:        map[string]*UDF{},
		Exceptions:  map[string]*Exception{},
		Roles:       map[string]*Role{},
	}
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
	// a cheap "does any row exist" query, not a full COUNT(*)).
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
	// DomainIsSystem is true when it's an implicit per-column domain.
	DomainName     string
	DomainIsSystem bool

	FieldType     int16  // RDB$FIELD_TYPE
	SubType       int16  // RDB$FIELD_SUB_TYPE
	Length        int16  // RDB$FIELD_LENGTH
	Precision     int16  // RDB$FIELD_PRECISION
	Scale         int16  // RDB$FIELD_SCALE
	CharLength    int16  // RDB$CHARACTER_LENGTH
	CharSetID     int16  // RDB$CHARACTER_SET_ID
	CollationID   int16  // effective RDB$COLLATION_ID
	CollationName string // resolved RDB$COLLATION_NAME when CollationID > 0

	// HasNulls may be set on target columns to indicate at least one row
	// currently contains NULL, preventing unsafe RDB$NULL_FLAG=1 updates.
	HasNulls bool
}

// Firebird RDB$USER_PRIVILEGES object and principal type codes.
const (
	ObjTypeRelation  int16 = 0
	ObjTypeView      int16 = 1
	ObjTypeTrigger   int16 = 2
	ObjTypeProcedure int16 = 5
	ObjTypeUser      int16 = 8
	ObjTypeRole      int16 = 13
)

// Grant represents a privilege entry in RDB$USER_PRIVILEGES.
type Grant struct {
	Privilege       string // "SELECT", "INSERT", "UPDATE", "DELETE", "EXECUTE", "REFERENCES", "MEMBER OF"
	ObjectName      string
	ObjectType      int16
	UserOrRole      string
	UserType        int16
	FieldName       string
	WithGrantOption bool
}

// Key builds a canonical map key uniquely identifying a grant rule.
func (g *Grant) Key() string {
	opt := "0"
	if g.WithGrantOption {
		opt = "1"
	}
	return fmt.Sprintf("%s|%d|%s|%s|%d|%s|%s",
		g.Privilege, g.ObjectType, g.ObjectName, g.FieldName, g.UserType, g.UserOrRole, opt)
}

// Domain is a user-defined domain (RDB$FIELDS entry not starting with "RDB$").
type Domain struct {
	Name string

	FieldType     int16
	SubType       int16
	Length        int16
	Precision     int16
	Scale         int16
	CharLength    int16
	CharSetID     int16
	CollationID   int16
	CollationName string

	NotNull          bool
	DefaultSource    string
	ValidationSource string // CHECK clause source, or ""
	ComputedSource   string
}

// Generator is a sequence (RDB$GENERATORS). Only its existence is tracked.
type Generator struct {
	Name string
}

// Index is a plain index (RDB$INDICES), excluding constraint-backing indexes.
type Index struct {
	Name       string
	TableName  string
	Unique     bool
	Descending bool
	Columns    []string // ordered by RDB$FIELD_POSITION
	Expression string   // non-empty => expression index ("COMPUTED BY (...)")
}

// Constraint is a PRIMARY KEY, UNIQUE, FOREIGN KEY or CHECK constraint.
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

	// CHECK only: the enforcing system trigger's source ("CHECK (<expr>)").
	CheckSource string
}

// Trigger is a table-bound or database-level trigger (RDB$TRIGGERS).
type Trigger struct {
	Name       string
	TableName  string
	Active     bool
	Sequence   int16
	RawType    int16
	Phase      string
	Event      string
	MultiEvent bool
	Source     string // body text (RDB$TRIGGER_SOURCE), starting at "AS"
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
	Name         string
	Columns      []string // ordered by RDB$FIELD_POSITION
	Source       string   // body text (RDB$VIEW_SOURCE), the "SELECT ..." after AS
	ColumnDetail []ViewColumn
}

// ViewColumn describes one view column's origin in the view's FROM clause.
type ViewColumn struct {
	Name      string
	BaseField string
	Context   string
}

// UDF is an external function declared in RDB$FUNCTIONS.
type UDF struct {
	Name           string
	ModuleName     string
	EntryPoint     string
	ReturnArgument int16 // 0 => separate return value at arg pos 0; >0 => RETURNS PARAMETER N
	Arguments      []UDFArgument
}

// UDFArgument is one argument (or return value at Position == 0) of a UDF.
type UDFArgument struct {
	Position   int16
	Mechanism  int16 // 0=BY VALUE, 1=BY REFERENCE, -1=BY REFERENCE FREE_IT, 2/-2=BY DESCRIPTOR
	FieldType  int16
	SubType    int16
	Length     int16
	Precision  int16
	Scale      int16
	CharLength int16
	CharSetID  int16
}

// Exception is a user-defined PSQL exception (RDB$EXCEPTIONS).
type Exception struct {
	Name    string
	Message string
}

// Role is a user-defined SQL role (RDB$ROLES).
type Role struct {
	Name string
}
