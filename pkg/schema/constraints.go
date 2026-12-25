package schema

const constraintsBatchQuery = `
SELECT rc.RDB$CONSTRAINT_NAME,
       rc.RDB$CONSTRAINT_TYPE,
       rc.RDB$RELATION_NAME,
       rc.RDB$INDEX_NAME,
       rf.RDB$UPDATE_RULE,
       rf.RDB$DELETE_RULE,
       uq.RDB$RELATION_NAME,
       uq.RDB$INDEX_NAME
FROM RDB$RELATION_CONSTRAINTS rc
LEFT JOIN RDB$REF_CONSTRAINTS rf ON rf.RDB$CONSTRAINT_NAME = rc.RDB$CONSTRAINT_NAME
LEFT JOIN RDB$RELATION_CONSTRAINTS uq ON uq.RDB$CONSTRAINT_NAME = rf.RDB$CONST_NAME_UQ
WHERE rc.RDB$CONSTRAINT_TYPE IN ('PRIMARY KEY', 'UNIQUE', 'FOREIGN KEY', 'CHECK')
ORDER BY rc.RDB$RELATION_NAME, rc.RDB$CONSTRAINT_NAME
`

const checkSourcesBatchQuery = `
SELECT cc.RDB$CONSTRAINT_NAME, t.RDB$TRIGGER_SOURCE
FROM RDB$CHECK_CONSTRAINTS cc
JOIN RDB$RELATION_CONSTRAINTS rc ON rc.RDB$CONSTRAINT_NAME = cc.RDB$CONSTRAINT_NAME
JOIN RDB$TRIGGERS t ON t.RDB$TRIGGER_NAME = cc.RDB$TRIGGER_NAME
WHERE rc.RDB$CONSTRAINT_TYPE = 'CHECK'
ORDER BY cc.RDB$CONSTRAINT_NAME, cc.RDB$TRIGGER_NAME
`

func (s *session) readConstraints(schema *Schema, segments map[string][]string) error {
	rows, err := s.tx.Query(constraintsBatchQuery)
	if err != nil {
		return err
	}

	type rawConstraint struct {
		name, ctype, tableName               string
		indexName, updateRule, deleteRule    any
		refTable, refIndex                   any
	}
	var items []rawConstraint
	hasCheck := false
	for rows.Next() {
		var r rawConstraint
		if err := rows.Scan(
			&r.name, &r.ctype, &r.tableName, &r.indexName,
			&r.updateRule, &r.deleteRule, &r.refTable, &r.refIndex,
		); err != nil {
			rows.Close()
			return err
		}
		if r.ctype == "CHECK" {
			hasCheck = true
		}
		items = append(items, r)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}

	var checkSources map[string]string
	if hasCheck {
		checkSources, err = s.readAllCheckSources()
		if err != nil {
			return err
		}
	}

	for _, r := range items {
		c := &Constraint{Name: r.name, TableName: r.tableName, Type: r.ctype}
		switch r.ctype {
		case "PRIMARY KEY", "UNIQUE":
			c.Columns = segments[asString(r.indexName)]
		case "FOREIGN KEY":
			c.Columns = segments[asString(r.indexName)]
			c.UpdateRule = asString(r.updateRule)
			c.DeleteRule = asString(r.deleteRule)
			c.RefTableName = asString(r.refTable)
			c.RefColumns = segments[asString(r.refIndex)]
		case "CHECK":
			c.CheckSource = checkSources[r.name]
		}
		schema.Constraints[r.name] = c
	}
	return nil
}

func (s *session) readAllCheckSources() (map[string]string, error) {
	rows, err := s.tx.Query(checkSourcesBatchQuery)
	if err != nil {
		return nil, err
	}

	type rawCheck struct {
		name       string
		sourceBlob any
	}
	var items []rawCheck
	for rows.Next() {
		var r rawCheck
		if err := rows.Scan(&r.name, &r.sourceBlob); err != nil {
			rows.Close()
			return nil, err
		}
		items = append(items, r)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}

	out := map[string]string{}
	for _, r := range items {
		if _, exists := out[r.name]; exists {
			continue
		}
		text, err := s.queryBlob(asBlobID(r.sourceBlob))
		if err != nil {
			return nil, err
		}
		if text != "" {
			out[r.name] = text
		}
	}
	return out, nil
}
