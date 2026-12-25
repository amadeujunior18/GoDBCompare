package schema

import "strings"

const rolesQuery = `
SELECT r.RDB$ROLE_NAME
FROM RDB$ROLES r
WHERE (r.RDB$SYSTEM_FLAG = 0 OR r.RDB$SYSTEM_FLAG IS NULL)
  AND r.RDB$ROLE_NAME NOT STARTING WITH 'RDB$'
ORDER BY r.RDB$ROLE_NAME
`

func (s *session) readRoles(schema *Schema) error {
	rows, err := s.tx.Query(rolesQuery)
	if err != nil {
		return err
	}
	defer rows.Close()

	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return err
		}
		name = strings.TrimSpace(name)
		schema.Roles[name] = &Role{Name: name}
	}
	return rows.Err()
}
