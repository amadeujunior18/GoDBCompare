package ddl

import (
	"strings"

	"godbcompare/pkg/schema"
)

// indexDropDDL renders DROP INDEX, used together with indexCreateDDL when a
// non-unique index exists on target with a different definition — an index
// holds no data, so DROP+CREATE is safe (see pkg/diff.diffIndexes for the
// UNIQUE guardrail).
func indexDropDDL(name string) string {
	return "DROP INDEX " + quoteIdent(name) + ";"
}

func indexCreateDDL(idx *schema.Index) string {
	var b strings.Builder
	b.WriteString("CREATE ")
	if idx.Unique {
		b.WriteString("UNIQUE ")
	}
	if idx.Descending {
		b.WriteString("DESC ")
	}
	b.WriteString("INDEX " + quoteIdent(idx.Name) + " ON " + quoteIdent(idx.TableName))
	if idx.Expression != "" {
		// RDB$EXPRESSION_SOURCE stores the parenthesized expression itself,
		// consistent with RDB$COMPUTED_SOURCE for computed columns.
		b.WriteString(" COMPUTED BY " + idx.Expression)
	} else {
		b.WriteString(" (" + quoteIdentList(idx.Columns) + ")")
	}
	b.WriteString(";")
	return b.String()
}
