package ddl

import (
	"fmt"
	"strings"
)

// columnRepositionDDL renders a direct RDB$RELATION_FIELDS update to fix a
// column's ordinal position. There is no clean DSQL for reordering an
// existing column (Firebird's ALTER TABLE ADD always appends at the end),
// so this manipulates the system catalog directly — safe here because it
// only changes column *order* (display/enumeration order for things like
// unqualified "SELECT *" or positional "INSERT ... VALUES (...)"), never
// touching any actual row data. This is the same technique used by mature
// Firebird schema-compare tools for this exact purpose.
func columnRepositionDDL(tableName, columnName string, newPosition int16) []string {
	stmt := fmt.Sprintf(
		"UPDATE RDB$RELATION_FIELDS SET RDB$FIELD_POSITION=%d WHERE RDB$RELATION_NAME=%s AND RDB$FIELD_NAME=%s;",
		newPosition, sqlLiteral(tableName), sqlLiteral(columnName),
	)
	return []string{stmt}
}

// sqlLiteral escapes a trusted identifier (read back from the database's
// own system tables, never end-user input) for inlining into a query as a
// string literal.
func sqlLiteral(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}
