package schema

import "strings"

const viewsQuery = `
SELECT r.RDB$RELATION_NAME, r.RDB$VIEW_SOURCE
FROM RDB$RELATIONS r
WHERE r.RDB$VIEW_BLR IS NOT NULL
  AND (r.RDB$SYSTEM_FLAG = 0 OR r.RDB$SYSTEM_FLAG IS NULL)
ORDER BY r.RDB$RELATION_NAME
`

const allViewRelationsQuery = `
SELECT vr.RDB$VIEW_NAME, vr.RDB$VIEW_CONTEXT, vr.RDB$CONTEXT_NAME
FROM RDB$VIEW_RELATIONS vr
JOIN RDB$RELATIONS r ON r.RDB$RELATION_NAME = vr.RDB$VIEW_NAME
WHERE r.RDB$VIEW_BLR IS NOT NULL
  AND (r.RDB$SYSTEM_FLAG = 0 OR r.RDB$SYSTEM_FLAG IS NULL)
`

const allViewColumnsQuery = `
SELECT rf.RDB$RELATION_NAME, rf.RDB$FIELD_NAME, rf.RDB$BASE_FIELD, rf.RDB$VIEW_CONTEXT
FROM RDB$RELATION_FIELDS rf
JOIN RDB$RELATIONS r ON r.RDB$RELATION_NAME = rf.RDB$RELATION_NAME
WHERE r.RDB$VIEW_BLR IS NOT NULL
  AND (r.RDB$SYSTEM_FLAG = 0 OR r.RDB$SYSTEM_FLAG IS NULL)
ORDER BY rf.RDB$RELATION_NAME, rf.RDB$FIELD_POSITION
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
	if len(items) == 0 {
		return nil
	}

	contextsByView, err := s.readAllViewContexts()
	if err != nil {
		return err
	}
	colsByView, err := s.readAllViewColumns(contextsByView)
	if err != nil {
		return err
	}

	for _, r := range items {
		source, err := s.queryBlob(asBlobID(r.sourceBlob))
		if err != nil {
			return err
		}

		detail := colsByView[r.name]
		cols := make([]string, len(detail))
		for i, d := range detail {
			cols[i] = d.Name
		}

		schema.Views[r.name] = &View{Name: r.name, Columns: cols, Source: source, ColumnDetail: detail}
	}
	return nil
}

func (s *session) readAllViewContexts() (map[string]map[int16]string, error) {
	rows, err := s.tx.Query(allViewRelationsQuery)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string]map[int16]string{}
	for rows.Next() {
		var viewName string
		var context, contextName any
		if err := rows.Scan(&viewName, &context, &contextName); err != nil {
			return nil, err
		}
		m := out[viewName]
		if m == nil {
			m = map[int16]string{}
			out[viewName] = m
		}
		m[asInt16(context)] = asString(contextName)
	}
	return out, rows.Err()
}

func (s *session) readAllViewColumns(contexts map[string]map[int16]string) (map[string][]ViewColumn, error) {
	rows, err := s.tx.Query(allViewColumnsQuery)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string][]ViewColumn{}
	for rows.Next() {
		var viewName string
		var name, baseField, viewContext any
		if err := rows.Scan(&viewName, &name, &baseField, &viewContext); err != nil {
			return nil, err
		}
		var ctxName string
		if m := contexts[viewName]; m != nil {
			ctxName = m[asInt16(viewContext)]
		}
		out[viewName] = append(out[viewName], ViewColumn{
			Name:      asString(name),
			BaseField: asString(baseField),
			Context:   ctxName,
		})
	}
	return out, rows.Err()
}

// RewrittenSource returns the view's body with a bare "SELECT * FROM ..."
// replaced by an explicit projection of the view's own (frozen) column
// list, qualified per FROM-clause context when available.
func (v *View) RewrittenSource() string {
	if len(v.Columns) == 0 {
		return v.Source
	}

	if rest, ok := selectStarRest(v.Source); ok {
		return "SELECT " + v.projectionList() + rest
	}

	if !v.allColumnsPlain() {
		return v.Source
	}
	rest, ok := topLevelFromRest(v.Source)
	if !ok {
		return v.Source
	}
	return "SELECT " + v.projectionList() + " " + rest
}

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
// start of source with an explicit unqualified projection of columns.
func RewriteSelectStar(source string, columns []string) string {
	rest, ok := selectStarRest(source)
	if !ok {
		return source
	}
	return "SELECT " + quoteIdentList(columns) + rest
}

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
