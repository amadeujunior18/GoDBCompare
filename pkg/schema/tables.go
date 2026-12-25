package schema

import (
	"fmt"
	"strings"

	"godbcompare/internal/fbclient"
)

const tablesQuery = `
SELECT r.RDB$RELATION_NAME, r.RDB$DESCRIPTION
FROM RDB$RELATIONS r
WHERE (r.RDB$SYSTEM_FLAG = 0 OR r.RDB$SYSTEM_FLAG IS NULL)
  AND r.RDB$VIEW_BLR IS NULL
ORDER BY r.RDB$RELATION_NAME
`

func (s *session) readTables(schema *Schema) error {
	rows, err := s.tx.Query(tablesQuery)
	if err != nil {
		return err
	}

	type rawTable struct {
		name            string
		descriptionBlob any
	}
	var rawItems []rawTable
	for rows.Next() {
		var rt rawTable
		if err := rows.Scan(&rt.name, &rt.descriptionBlob); err != nil {
			rows.Close()
			return err
		}
		rawItems = append(rawItems, rt)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}

	for _, rt := range rawItems {
		if err := s.checkCtx(); err != nil {
			return err
		}
		desc, err := s.queryBlob(asBlobID(rt.descriptionBlob))
		if err != nil {
			return err
		}
		table := &Table{Name: rt.name, Description: desc, Columns: map[string]*Column{}}
		if s.opts.IncludeRowMetadata {
			isEmpty, err := s.readTableIsEmpty(rt.name)
			if err != nil {
				return err
			}
			table.IsEmpty = isEmpty
		}
		schema.Tables[rt.name] = table
	}
	return nil
}

func (s *session) readTableIsEmpty(tableName string) (bool, error) {
	query := fmt.Sprintf(`SELECT 1 FROM %s ROWS 1`, quoteIdent(tableName))
	rows, err := s.tx.Query(query)
	if err != nil {
		return false, err
	}
	defer rows.Close()

	hasRow := rows.Next()
	if err := rows.Err(); err != nil {
		return false, err
	}
	return !hasRow, nil
}

// TableColumnHasNulls checks via a read-only transaction whether tableName
// currently contains at least one row where columnName IS NULL.
func TableColumnHasNulls(conn *fbclient.Connection, tableName, columnName string) (bool, error) {
	tx, err := conn.BeginRead()
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()

	query := fmt.Sprintf(`SELECT 1 FROM %s WHERE %s IS NULL ROWS 1`,
		quoteIdent(tableName), quoteIdent(columnName))
	rows, err := tx.Query(query)
	if err != nil {
		return false, err
	}
	hasNull := rows.Next()
	iterErr := rows.Err()
	_ = rows.Close()
	if iterErr != nil {
		return false, iterErr
	}
	_ = tx.Commit()
	return hasNull, nil
}

const listTableNamesQuery = `
SELECT r.RDB$RELATION_NAME
FROM RDB$RELATIONS r
WHERE (r.RDB$SYSTEM_FLAG = 0 OR r.RDB$SYSTEM_FLAG IS NULL)
  AND r.RDB$VIEW_BLR IS NULL
ORDER BY r.RDB$RELATION_NAME
`

// ListTableNames returns just the user table names over a read-only transaction.
func ListTableNames(conn *fbclient.Connection) ([]string, error) {
	tx, err := conn.BeginRead()
	if err != nil {
		return nil, err
	}

	rows, err := tx.Query(listTableNamesQuery)
	if err != nil {
		_ = tx.Rollback()
		return nil, err
	}

	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			_ = tx.Rollback()
			return nil, err
		}
		names = append(names, name)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		_ = tx.Rollback()
		return nil, err
	}

	return names, tx.Commit()
}

func quoteIdent(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}
