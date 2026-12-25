package schema

import "fmt"

const indexesQuery = `
SELECT i.RDB$INDEX_NAME, i.RDB$RELATION_NAME, i.RDB$UNIQUE_FLAG, i.RDB$INDEX_TYPE, i.RDB$EXPRESSION_SOURCE
FROM RDB$INDICES i
WHERE (i.RDB$SYSTEM_FLAG = 0 OR i.RDB$SYSTEM_FLAG IS NULL)
  AND NOT EXISTS (
    SELECT 1 FROM RDB$RELATION_CONSTRAINTS rc WHERE rc.RDB$INDEX_NAME = i.RDB$INDEX_NAME
  )
ORDER BY i.RDB$RELATION_NAME, i.RDB$INDEX_NAME
`

const indexSegmentsQueryTemplate = `
SELECT s.RDB$FIELD_NAME
FROM RDB$INDEX_SEGMENTS s
WHERE s.RDB$INDEX_NAME = %s
ORDER BY s.RDB$FIELD_POSITION
`

// readIndexSegments returns the ordered column list for any index (plain or
// constraint-backing) — shared by indexes.go and constraints.go.
func (s *session) readIndexSegments(indexName string) ([]string, error) {
	if indexName == "" {
		return nil, nil
	}
	query := fmt.Sprintf(indexSegmentsQueryTemplate, sqlLiteral(indexName))
	rows, err := s.tx.Query(query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var cols []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		cols = append(cols, name)
	}
	return cols, rows.Err()
}

func (s *session) readIndexes(schema *Schema) error {
	rows, err := s.tx.Query(indexesQuery)
	if err != nil {
		return err
	}

	type rawIndex struct {
		name, tableName string
		unique          any
		indexType       any
		expressionBlob  any
	}
	var items []rawIndex
	for rows.Next() {
		var r rawIndex
		if err := rows.Scan(&r.name, &r.tableName, &r.unique, &r.indexType, &r.expressionBlob); err != nil {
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
		cols, err := s.readIndexSegments(r.name)
		if err != nil {
			return err
		}
		expr, err := s.queryBlob(asBlobID(r.expressionBlob))
		if err != nil {
			return err
		}

		schema.Indexes[r.name] = &Index{
			Name:       r.name,
			TableName:  r.tableName,
			Unique:     asBool(r.unique),
			Descending: asInt16(r.indexType) == 1,
			Columns:    cols,
			Expression: expr,
		}
	}
	return nil
}
