package ddl

import (
	"strings"

	"godbcompare/pkg/schema"
)

// tableDDL renders CREATE TABLE for a brand-new table. Constraints and
// indexes are never inlined here — they are emitted as separate later
// changes (see pkg/diff dependency ordering), so this handles column
// definitions only.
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

// columnAddDDL renders ALTER TABLE ADD for a new column on an existing table.
func columnAddDDL(tableName string, c *schema.Column) string {
	return "ALTER TABLE " + quoteIdent(tableName) + " ADD " + columnDefinition(c) + ";"
}

// columnAlterDDL renders a type widening for an existing column (the only
// kind of column alter pkg/diff ever emits — see rules.go isSafeWiden).
func columnAlterDDL(tableName string, c *schema.Column) string {
	return "ALTER TABLE " + quoteIdent(tableName) + " ALTER COLUMN " + quoteIdent(c.Name) +
		" TYPE " + renderType(columnTypeParams(c)) + ";"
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
	return "UPDATE RDB$RELATIONS SET RDB$DESCRIPTION = " + sqlLiteral(description) +
		" WHERE RDB$RELATION_NAME = " + sqlLiteral(tableName) + ";"
}

func columnDescriptionUpdateDDL(tableName, columnName, description string) string {
	return "UPDATE RDB$RELATION_FIELDS SET RDB$DESCRIPTION = " + sqlLiteral(description) +
		" WHERE RDB$RELATION_NAME = " + sqlLiteral(tableName) + " AND RDB$FIELD_NAME = " + sqlLiteral(columnName) + ";"
}

func columnDefaultUpdateDDL(tableName, columnName, defaultSource string) string {
	return "UPDATE RDB$RELATION_FIELDS SET RDB$DEFAULT_SOURCE = " + sqlLiteral(defaultSource) +
		" WHERE RDB$RELATION_NAME = " + sqlLiteral(tableName) + " AND RDB$FIELD_NAME = " + sqlLiteral(columnName) + ";"
}

func grantAddDDL(g *schema.Grant) string {
	target := quoteIdent(g.ObjectName)
	// EXECUTE is only grantable on procedures, and Firebird's grammar
	// requires the PROCEDURE keyword there — "GRANT EXECUTE ON "SP_X"" is a
	// syntax error ("Token unknown"), confirmed against live databases.
	if g.Privilege == "EXECUTE" {
		target = "PROCEDURE " + target
	}
	return "GRANT " + g.Privilege + " ON " + target + " TO " + quoteIdent(g.UserOrRole) + ";"
}

// columnDefinition renders one column's definition as used inside CREATE
// TABLE and ALTER TABLE ADD: "name TYPE-or-DOMAIN [DEFAULT ...] [NOT NULL]",
// or "name COMPUTED BY (expr)" for a computed column.
func columnDefinition(c *schema.Column) string {
	var b strings.Builder
	b.WriteString(quoteIdent(c.Name) + " ")

	if c.ComputedSource != "" {
		// RDB$COMPUTED_SOURCE stores just the parenthesized expression,
		// e.g. "(AMOUNT || ' total')" — no "COMPUTED BY" wrapper included.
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
	return b.String()
}

func tableDropDDL(tableName string) string {
	return "DROP TABLE " + quoteIdent(tableName) + ";"
}
