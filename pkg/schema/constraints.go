package schema

import "fmt"

const constraintsQuery = `
SELECT rc.RDB$CONSTRAINT_NAME, rc.RDB$CONSTRAINT_TYPE, rc.RDB$RELATION_NAME, rc.RDB$INDEX_NAME
FROM RDB$RELATION_CONSTRAINTS rc
WHERE rc.RDB$CONSTRAINT_TYPE IN ('PRIMARY KEY', 'UNIQUE', 'FOREIGN KEY', 'CHECK')
ORDER BY rc.RDB$RELATION_NAME, rc.RDB$CONSTRAINT_NAME
`

const refConstraintQueryTemplate = `
SELECT rf.RDB$CONST_NAME_UQ, rf.RDB$UPDATE_RULE, rf.RDB$DELETE_RULE
FROM RDB$REF_CONSTRAINTS rf
WHERE rf.RDB$CONSTRAINT_NAME = %s
`

const constraintTableAndIndexQueryTemplate = `
SELECT rc.RDB$RELATION_NAME, rc.RDB$INDEX_NAME
FROM RDB$RELATION_CONSTRAINTS rc
WHERE rc.RDB$CONSTRAINT_NAME = %s
`

const checkTriggerNameQueryTemplate = `
SELECT cc.RDB$TRIGGER_NAME
FROM RDB$CHECK_CONSTRAINTS cc
WHERE cc.RDB$CONSTRAINT_NAME = %s
`

const triggerSourceByNameQueryTemplate = `
SELECT t.RDB$TRIGGER_SOURCE
FROM RDB$TRIGGERS t
WHERE t.RDB$TRIGGER_NAME = %s
`

func (s *session) readConstraints(schema *Schema) error {
	rows, err := s.tx.Query(constraintsQuery)
	if err != nil {
		return err
	}

	type rawConstraint struct {
		name, ctype, tableName string
		indexName              any
	}
	var items []rawConstraint
	for rows.Next() {
		var r rawConstraint
		if err := rows.Scan(&r.name, &r.ctype, &r.tableName, &r.indexName); err != nil {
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
		c := &Constraint{Name: r.name, TableName: r.tableName, Type: r.ctype}

		switch r.ctype {
		case "PRIMARY KEY", "UNIQUE":
			cols, err := s.readIndexSegments(asString(r.indexName))
			if err != nil {
				return err
			}
			c.Columns = cols

		case "FOREIGN KEY":
			cols, err := s.readIndexSegments(asString(r.indexName))
			if err != nil {
				return err
			}
			c.Columns = cols

			refConstName, updateRule, deleteRule, err := s.readRefConstraint(r.name)
			if err != nil {
				return err
			}
			c.UpdateRule = updateRule
			c.DeleteRule = deleteRule

			refTable, refIndex, err := s.readConstraintTableAndIndex(refConstName)
			if err != nil {
				return err
			}
			c.RefTableName = refTable
			refCols, err := s.readIndexSegments(refIndex)
			if err != nil {
				return err
			}
			c.RefColumns = refCols

		case "CHECK":
			triggerName, err := s.readCheckTriggerName(r.name)
			if err != nil {
				return err
			}
			if triggerName != "" {
				source, err := s.readTriggerSourceByName(triggerName)
				if err != nil {
					return err
				}
				c.CheckSource = source
			}
		}

		schema.Constraints[r.name] = c
	}
	return nil
}

func (s *session) readRefConstraint(constraintName string) (refConstName, updateRule, deleteRule string, err error) {
	query := fmt.Sprintf(refConstraintQueryTemplate, sqlLiteral(constraintName))
	rows, err := s.tx.Query(query)
	if err != nil {
		return "", "", "", err
	}
	defer rows.Close()

	if rows.Next() {
		if err := rows.Scan(&refConstName, &updateRule, &deleteRule); err != nil {
			return "", "", "", err
		}
	}
	return refConstName, updateRule, deleteRule, rows.Err()
}

func (s *session) readConstraintTableAndIndex(constraintName string) (tableName, indexName string, err error) {
	if constraintName == "" {
		return "", "", nil
	}
	query := fmt.Sprintf(constraintTableAndIndexQueryTemplate, sqlLiteral(constraintName))
	rows, err := s.tx.Query(query)
	if err != nil {
		return "", "", err
	}
	defer rows.Close()

	if rows.Next() {
		var idx any
		if err := rows.Scan(&tableName, &idx); err != nil {
			return "", "", err
		}
		indexName = asString(idx)
	}
	return tableName, indexName, rows.Err()
}

func (s *session) readCheckTriggerName(constraintName string) (string, error) {
	query := fmt.Sprintf(checkTriggerNameQueryTemplate, sqlLiteral(constraintName))
	rows, err := s.tx.Query(query)
	if err != nil {
		return "", err
	}
	defer rows.Close()

	var name string
	if rows.Next() {
		if err := rows.Scan(&name); err != nil {
			return "", err
		}
	}
	return name, rows.Err()
}

func (s *session) readTriggerSourceByName(triggerName string) (string, error) {
	query := fmt.Sprintf(triggerSourceByNameQueryTemplate, sqlLiteral(triggerName))
	rows, err := s.tx.Query(query)
	if err != nil {
		return "", err
	}
	defer rows.Close()

	var source string
	if rows.Next() {
		var blob any
		if err := rows.Scan(&blob); err != nil {
			return "", err
		}
		text, err := s.queryBlob(asBlobID(blob))
		if err != nil {
			return "", err
		}
		source = text
	}
	return source, rows.Err()
}
