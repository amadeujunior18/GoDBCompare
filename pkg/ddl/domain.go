package ddl

import (
	"strings"

	"godbcompare/pkg/schema"
)

// domainDDL renders CREATE DOMAIN. Per Firebird 2.5's grammar, the clause
// order is: AS <datatype> [DEFAULT ...] [NOT NULL] [CHECK (...)] [COLLATE ...].
func domainDDL(d *schema.Domain) string {
	var b strings.Builder
	b.WriteString("CREATE DOMAIN " + quoteIdent(d.Name) + " AS " + renderType(domainTypeParams(d)))
	if d.DefaultSource != "" {
		b.WriteString(" " + d.DefaultSource)
	}
	if d.NotNull {
		b.WriteString(" NOT NULL")
	}
	if d.ValidationSource != "" {
		b.WriteString(" " + d.ValidationSource)
	}
	b.WriteString(collationClause(d.CharSetID, d.CollationID, d.CollationName))
	b.WriteString(";")
	return b.String()
}
