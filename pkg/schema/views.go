package schema

import (
	"fmt"
	"strings"
)

const viewsQuery = `
SELECT r.RDB$RELATION_NAME, r.RDB$VIEW_SOURCE
FROM RDB$RELATIONS r
WHERE r.RDB$VIEW_BLR IS NOT NULL
  AND (r.RDB$SYSTEM_FLAG = 0 OR r.RDB$SYSTEM_FLAG IS NULL)
ORDER BY r.RDB$RELATION_NAME
`

const viewColumnsQueryTemplate = `
SELECT rf.RDB$FIELD_NAME, rf.RDB$BASE_FIELD, rf.RDB$VIEW_CONTEXT
FROM RDB$RELATION_FIELDS rf
WHERE rf.RDB$RELATION_NAME = %s
ORDER BY rf.RDB$FIELD_POSITION
`

const viewRelationsQueryTemplate = `
SELECT vr.RDB$VIEW_CONTEXT, vr.RDB$CONTEXT_NAME
FROM RDB$VIEW_RELATIONS vr
WHERE vr.RDB$VIEW_NAME = %s
`

func (s *session) readViews(schema *Schema) error {
	rows, err := s.tx.Query(viewsQuery)
	if err != nil {
		return err
	}

	type rawView struct {
		name       string
		sourceBlob any
	}
	var items []rawView
	for rows.Next() {
		var r rawView
		if err := rows.Scan(&r.name, &r.sourceBlob); err != nil {
			rows.Close()
			return err
		}
		items = append(items, r)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}

	for _, r := range items {
		source, err := s.queryBlob(asBlobID(r.sourceBlob))
		if err != nil {
			return err
		}

		detail, err := s.readViewColumns(r.name)
		if err != nil {
			return err
		}
		cols := make([]string, len(detail))
		for i, d := range detail {
			cols[i] = d.Name
		}

		schema.Views[r.name] = &View{Name: r.name, Columns: cols, Source: source, ColumnDetail: detail}
	}
	return nil
}

func (s *session) readViewColumns(viewName string) ([]ViewColumn, error) {
	contexts, err := s.readViewContexts(viewName)
	if err != nil {
		return nil, err
	}

	query := fmt.Sprintf(viewColumnsQueryTemplate, sqlLiteral(viewName))
	rows, err := s.tx.Query(query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var cols []ViewColumn
	for rows.Next() {
		var name, baseField, viewContext any
		if err := rows.Scan(&name, &baseField, &viewContext); err != nil {
			return nil, err
		}
		cols = append(cols, ViewColumn{
			Name:      asString(name),
			BaseField: asString(baseField),
			Context:   contexts[asInt16(viewContext)],
		})
	}
	return cols, rows.Err()
}

// readViewContexts maps a view's RDB$VIEW_CONTEXT numbers to the context
// name (table name or alias) as written in the view's FROM clause.
func (s *session) readViewContexts(viewName string) (map[int16]string, error) {
	query := fmt.Sprintf(viewRelationsQueryTemplate, sqlLiteral(viewName))
	rows, err := s.tx.Query(query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	contexts := map[int16]string{}
	for rows.Next() {
		var context, contextName any
		if err := rows.Scan(&context, &contextName); err != nil {
			return nil, err
		}
		contexts[asInt16(context)] = asString(contextName)
	}
	return contexts, rows.Err()
}

// RewrittenSource returns the view's body with a bare "SELECT * FROM ..."
// replaced by an explicit projection of the view's own (frozen) column
// list. Firebird resolves "*" at CREATE time and does not store which
// columns it picked, so recreating a "SELECT *" view fails with "number of
// columns does not match select list" once an underlying table has gained
// columns — even against an unmodified copy of master.
//
// When ColumnDetail is available (schemas read from a live database), each
// projected column is qualified with its FROM-clause context
// ("FARMACIAPOP"."FPO_LANC"): an unqualified projection is ambiguous when
// the view joins tables that share a column name (confirmed live:
// "Ambiguous field name between table MOVSAIDA and table ITEMSAIDA").
// Sources that don't start with a bare "SELECT *" are returned unchanged.
func (v *View) RewrittenSource() string {
	if len(v.Columns) == 0 {
		return v.Source
	}

	if rest, ok := selectStarRest(v.Source); ok {
		return "SELECT " + v.projectionList() + rest
	}

	// Explicit projections can ALSO fail to recreate: a column reference
	// that was unambiguous when the view was authored becomes ambiguous
	// once another joined table gains a column with the same name
	// (confirmed live: "Ambiguous field name between table MOVSAIDA and
	// table ITEMSAIDA : IPI"). When every view column maps to a plain base
	// column and the statement shape is simple (single SELECT, no
	// DISTINCT/FIRST/SKIP, no UNION), rebuild the whole projection fully
	// qualified from the frozen metadata; anything more exotic is left
	// untouched.
	if !v.allColumnsPlain() {
		return v.Source
	}
	rest, ok := topLevelFromRest(v.Source)
	if !ok {
		return v.Source
	}
	return "SELECT " + v.projectionList() + " " + rest
}

// allColumnsPlain reports whether every view column maps to a plain base
// column with a known FROM-clause context — i.e. no computed/expression
// columns, so the projection can be reconstructed from metadata alone.
func (v *View) allColumnsPlain() bool {
	if len(v.ColumnDetail) != len(v.Columns) {
		return false
	}
	for _, d := range v.ColumnDetail {
		if d.Context == "" || d.BaseField == "" {
			return false
		}
	}
	return true
}

// projectionList renders the view's frozen output columns as a projection,
// context-qualified when the metadata is available.
func (v *View) projectionList() string {
	items := make([]string, len(v.Columns))
	for i, name := range v.Columns {
		items[i] = quoteIdent(name)
		if i < len(v.ColumnDetail) {
			if d := v.ColumnDetail[i]; d.Context != "" && d.BaseField != "" {
				items[i] = quoteIdent(d.Context) + "." + quoteIdent(d.BaseField)
			}
		}
	}
	return strings.Join(items, ", ")
}

// topLevelFromRest scans a single plain "SELECT <cols> FROM ..." statement
// and returns everything starting at the top-level FROM keyword. It refuses
// (ok=false) anything whose projection can't be safely replaced wholesale:
// DISTINCT/FIRST/SKIP right after SELECT, a top-level UNION anywhere, or no
// top-level FROM at all (subqueries inside the projection sit behind
// parentheses, so depth tracking skips them — but such views have computed
// columns and are already rejected by allColumnsPlain).
func topLevelFromRest(source string) (rest string, ok bool) {
	trimmed := strings.TrimSpace(source)
	upper := strings.ToUpper(trimmed)
	if !strings.HasPrefix(upper, "SELECT") {
		return "", false
	}
	afterSelect := strings.TrimSpace(upper[len("SELECT"):])
	for _, kw := range []string{"DISTINCT", "FIRST", "SKIP"} {
		if strings.HasPrefix(afterSelect, kw) {
			return "", false
		}
	}

	depth := 0
	inString := false
	inQuotedIdent := false
	fromAt := -1
	for i := 0; i < len(upper); i++ {
		c := upper[i]
		switch {
		case inString:
			if c == '\'' {
				inString = false
			}
		case inQuotedIdent:
			if c == '"' {
				inQuotedIdent = false
			}
		case c == '\'':
			inString = true
		case c == '"':
			inQuotedIdent = true
		case c == '(':
			depth++
		case c == ')':
			depth--
		case depth == 0 && isWordBoundary(upper, i, "UNION"):
			return "", false
		case depth == 0 && fromAt < 0 && isWordBoundary(upper, i, "FROM"):
			fromAt = i
		}
	}
	if fromAt < 0 {
		return "", false
	}
	return trimmed[fromAt:], true
}

// isWordBoundary reports whether word starts at position i in s as a whole
// word (not part of a longer identifier).
func isWordBoundary(s string, i int, word string) bool {
	if !strings.HasPrefix(s[i:], word) {
		return false
	}
	if i > 0 && isIdentChar(s[i-1]) {
		return false
	}
	end := i + len(word)
	return end >= len(s) || !isIdentChar(s[end])
}

func isIdentChar(c byte) bool {
	return c == '_' || c == '$' ||
		(c >= '0' && c <= '9') || (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')
}

// RewriteSelectStar replaces a bare, unqualified "SELECT * FROM ..." at the
// start of source with an explicit unqualified projection of columns. Kept
// for equality checks against target views created by earlier versions of
// this tool, which stored this exact form; new DDL uses View.RewrittenSource.
func RewriteSelectStar(source string, columns []string) string {
	rest, ok := selectStarRest(source)
	if !ok {
		return source
	}
	return "SELECT " + quoteIdentList(columns) + rest
}

// selectStarRest reports whether source starts with a bare "SELECT * FROM"
// and, if so, returns everything after the "*".
func selectStarRest(source string) (rest string, ok bool) {
	trimmed := strings.TrimSpace(source)
	upper := strings.ToUpper(trimmed)
	if !strings.HasPrefix(upper, "SELECT *") {
		return "", false
	}

	rest = trimmed[len("SELECT *"):]
	if !strings.HasPrefix(strings.TrimSpace(strings.ToUpper(rest)), "FROM") {
		return "", false
	}
	return rest, true
}

func quoteIdentList(cols []string) string {
	quoted := make([]string, len(cols))
	for i, c := range cols {
		quoted[i] = quoteIdent(c)
	}
	return strings.Join(quoted, ", ")
}
