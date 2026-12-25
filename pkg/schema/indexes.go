package schema

const allIndexSegmentsQuery = `
SELECT s.RDB$INDEX_NAME, s.RDB$FIELD_NAME
FROM RDB$INDEX_SEGMENTS s
ORDER BY s.RDB$INDEX_NAME, s.RDB$FIELD_POSITION
`

const indexesQuery = `
SELECT i.RDB$INDEX_NAME, i.RDB$RELATION_NAME, i.RDB$UNIQUE_FLAG, i.RDB$INDEX_TYPE, i.RDB$EXPRESSION_SOURCE
FROM RDB$INDICES i
WHERE (i.RDB$SYSTEM_FLAG = 0 OR i.RDB$SYSTEM_FLAG IS NULL)
  AND NOT EXISTS (
    SELECT 1 FROM RDB$RELATION_CONSTRAINTS rc WHERE rc.RDB$INDEX_NAME = i.RDB$INDEX_NAME
  )
ORDER BY i.RDB$RELATION_NAME, i.RDB$INDEX_NAME
`

// readIndexesAndConstraints loads all index segments once and shares them
// between readIndexes and readConstraints, eliminating hundreds of N+1 queries.
func (s *session) readIndexesAndConstraints(schema *Schema) error {
	segments, err := s.readAllIndexSegments()
	if err != nil {
		return err
	}
	if err := s.readIndexes(schema, segments); err != nil {
		return err
	}
	return s.readConstraints(schema, segments)
}

func (s *session) readAllIndexSegments() (map[string][]string, error) {
	rows, err := s.tx.Query(allIndexSegmentsQuery)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	segments := map[string][]string{}
	for rows.Next() {
		var indexName, fieldName string
		if err := rows.Scan(&indexName, &fieldName); err != nil {
			return nil, err
		}
		segments[indexName] = append(segments[indexName], fieldName)
	}
	return segments, rows.Err()
}

func (s *session) readIndexes(schema *Schema, segments map[string][]string) error {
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
		expr, err := s.queryBlob(asBlobID(r.expressionBlob))
		if err != nil {
			return err
		}

		schema.Indexes[r.name] = &Index{
			Name:       r.name,
			TableName:  r.tableName,
			Unique:     asBool(r.unique),
			Descending: asInt16(r.indexType) == 1,
			Columns:    segments[r.name],
			Expression: expr,
		}
	}
	return nil
}
