package ddl

import (
	"strings"

	"godbcompare/pkg/schema"
)

func viewDDL(v *schema.View, existsOnTarget bool) []string {
	source := v.RewrittenSource()

	var b strings.Builder
	b.WriteString("CREATE OR ALTER VIEW " + quoteIdent(v.Name))
	if len(v.Columns) > 0 {
		b.WriteString(" (" + quoteIdentList(v.Columns) + ")")
	}
	b.WriteString("\nAS\n")
	b.WriteString(source)
	b.WriteString(";")

	stmts := []string{b.String()}
	if source != v.Source {
		stmts = append(stmts,
			"UPDATE RDB$RELATIONS SET RDB$VIEW_SOURCE = "+sqlLiteral(v.Source)+
				" WHERE RDB$RELATION_NAME = "+sqlLiteral(v.Name)+";")
	}

	return stmts
}

func viewDropDDL(name string) string {
	return "DROP VIEW " + quoteIdent(name) + ";"
}
