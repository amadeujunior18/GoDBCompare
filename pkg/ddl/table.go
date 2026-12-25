package ddl

import (
	"strings"

	"godbcompare/pkg/schema"
)

// tableDDL renders CREATE TABLE for a brand-new table (columns only; indexes
// and constraints are emitted as separate dependency-ordered changes).
func tableDDL(t *schema.Table) string {
	var b strings.Builder
	b.WriteString("CREATE TABLE " + quoteIdent(t.Name) + " (\n")
	for i, name := range t.ColumnOrder {
		b.WriteString("  " + columnDefinition(t.Columns[name]))
		if i < len(t.ColumnOrder)-1 {
			b.WriteString(",")
		}
		b.WriteString("\n")
	}
	b.WriteString(");")
	return b.String()
}

func tableDropDDL(tableName string) string {
	return "DROP TABLE " + quoteIdent(tableName) + ";"
}

// columnAddDDL renders ALTER TABLE ADD for a new column on an existing table.
func columnAddDDL(tableName string, c *schema.Column) string {
	return "ALTER TABLE " + quoteIdent(tableName) + " ADD " + columnDefinition(c) + ";"
}

// columnAlterDDL renders a physical datatype widening for an existing column.
func columnAlterDDL(tableName string, c *schema.Column) string {
	return "ALTER TABLE " + quoteIdent(tableName) + " ALTER COLUMN " + quoteIdent(c.Name) +
		" TYPE " + renderType(columnTypeParams(c)) + ";"
}

// columnComputedAlterDDL renders ALTER TABLE ... ALTER COLUMN ... COMPUTED BY (...).
func columnComputedAlterDDL(tableName string, c *schema.Column) string {
	return "ALTER TABLE " + quoteIdent(tableName) + " ALTER COLUMN " + quoteIdent(c.Name) +
		" COMPUTED BY " + c.ComputedSource + ";"
}

func columnNullFlagClearDDL(tableName, columnName string) string {
	return "UPDATE RDB$RELATION_FIELDS SET RDB$NULL_FLAG = NULL WHERE RDB$FIELD_NAME = " +
		sqlLiteral(columnName) + " AND RDB$RELATION_NAME = " + sqlLiteral(tableName) + ";"
}

func columnNullFlagSetDDL(tableName, columnName string) string {
	return "UPDATE RDB$RELATION_FIELDS SET RDB$NULL_FLAG = 1 WHERE RDB$FIELD_NAME = " +
		sqlLiteral(columnName) + " AND RDB$RELATION_NAME = " + sqlLiteral(tableName) + ";"
}

func tableDescriptionUpdateDDL(tableName, description string) string {
	return "UPDATE RDB$RELATIONS SET RDB$DESCRIPTION = " + sqlNullableLiteral(description) +
		" WHERE RDB$RELATION_NAME = " + sqlLiteral(tableName) + ";"
}

func columnDescriptionUpdateDDL(tableName, columnName, description string) string {
	return "UPDATE RDB$RELATION_FIELDS SET RDB$DESCRIPTION = " + sqlNullableLiteral(description) +
		" WHERE RDB$RELATION_NAME = " + sqlLiteral(tableName) + " AND RDB$FIELD_NAME = " + sqlLiteral(columnName) + ";"
}

func columnDefaultUpdateDDL(tableName, columnName, defaultSource string) string {
	return "UPDATE RDB$RELATION_FIELDS SET RDB$DEFAULT_SOURCE = " + sqlNullableLiteral(defaultSource) +
		" WHERE RDB$RELATION_NAME = " + sqlLiteral(tableName) + " AND RDB$FIELD_NAME = " + sqlLiteral(columnName) + ";"
}

// columnDefinition renders one column's definition as used inside CREATE TABLE
// and ALTER TABLE ADD:
//   "name TYPE-or-DOMAIN [DEFAULT ...] [NOT NULL] [COLLATE ...]"
// or
//   "name COMPUTED BY (expr)".
func columnDefinition(c *schema.Column) string {
	var b strings.Builder
	b.WriteString(quoteIdent(c.Name) + " ")

	if c.ComputedSource != "" {
		b.WriteString("COMPUTED BY " + c.ComputedSource)
		return b.String()
	}

	if c.DomainName != "" && !c.DomainIsSystem {
		b.WriteString(quoteIdent(c.DomainName))
	} else {
		b.WriteString(renderType(columnTypeParams(c)))
	}

	if c.DefaultSource != "" {
		b.WriteString(" " + c.DefaultSource)
	}
	if c.NotNull {
		b.WriteString(" NOT NULL")
	}
	b.WriteString(collationClause(c.CharSetID, c.CollationID, c.CollationName))
	return b.String()
}

func sqlNullableLiteral(s string) string {
	if s == "" {
		return "NULL"
	}
	return sqlLiteral(s)
}
