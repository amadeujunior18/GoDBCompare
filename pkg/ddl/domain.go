package ddl

import (
	"strings"

	"godbcompare/pkg/schema"
)

// domainDDL renders CREATE DOMAIN. DefaultSource and ValidationSource are
// stored by Firebird already including their keywords ("DEFAULT ...",
// "CHECK (...)"), so they're appended verbatim.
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
	b.WriteString(";")
	return b.String()
}
