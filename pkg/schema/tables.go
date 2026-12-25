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
		desc, err := s.queryBlob(asBlobID(rt.descriptionBlob))
		if err != nil {
			return err
		}
		table := &Table{Name: rt.name, Description: desc, Columns: map[string]*Column{}}
		if err := s.readColumns(table); err != nil {
			return err
		}
		isEmpty, err := s.readTableIsEmpty(rt.name)
		if err != nil {
			return err
		}
		table.IsEmpty = isEmpty
		schema.Tables[rt.name] = table
	}
	return nil
}

// readTableIsEmpty checks whether a table has zero rows via a cheap
// existence query (stops at the first row, never a full COUNT(*) scan).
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

const listTableNamesQuery = `
SELECT r.RDB$RELATION_NAME
FROM RDB$RELATIONS r
WHERE (r.RDB$SYSTEM_FLAG = 0 OR r.RDB$SYSTEM_FLAG IS NULL)
  AND r.RDB$VIEW_BLR IS NULL
ORDER BY r.RDB$RELATION_NAME
`

// ListTableNames returns just the user table names (same RDB$RELATIONS
// filter as Read), without reading columns/domains/etc. Used by pkg/apply
// for its before/after row-count safety check, where the full Schema model
// isn't needed.
func ListTableNames(conn *fbclient.Connection) ([]string, error) {
	tx, err := conn.Begin()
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

// quoteIdent renders a Firebird identifier as a quoted identifier,
// preserving exact case as read from metadata.
func quoteIdent(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}
