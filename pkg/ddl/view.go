package ddl

import (
	"strings"

	"godbcompare/pkg/schema"
)

// viewDDL renders the statement(s) needed to create/replace a view.
// RDB$VIEW_SOURCE stores just the SELECT statement, without the "AS"
// keyword.
func viewDDL(v *schema.View, existsOnTarget bool) []string {
	// A bare "SELECT *" body is rewritten to the view's frozen column list
	// (qualified per FROM-clause context when known) — see
	// schema.View.RewrittenSource for why both matter. Creating with the
	// original "SELECT *" body is NOT an option: confirmed live that
	// "CREATE VIEW v (27 cols) AS SELECT *" fails with "number of columns
	// does not match select list" once the base table has 28.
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

	// When the body had to be rewritten, patch the stored source text back
	// to master's original afterwards. The compiled view (BLR) keeps the
	// working rewritten projection; RDB$VIEW_SOURCE is display-only
	// metadata, and making it byte-identical to master means both this
	// tool's diff and external schema-compare tools see the views as equal
	// instead of re-flagging them forever. Same system-table precedent as
	// the RDB$FIELD_POSITION updates for column order.
	if source != v.Source {
		stmts = append(stmts,
			"UPDATE RDB$RELATIONS SET RDB$VIEW_SOURCE = "+sqlLiteral(v.Source)+
				" WHERE RDB$RELATION_NAME = "+sqlLiteral(v.Name)+";")
	}

	return stmts
}
