package schema

import "strings"

const exceptionsQuery = `
SELECT e.RDB$EXCEPTION_NAME, e.RDB$MESSAGE
FROM RDB$EXCEPTIONS e
WHERE (e.RDB$SYSTEM_FLAG = 0 OR e.RDB$SYSTEM_FLAG IS NULL)
ORDER BY e.RDB$EXCEPTION_NAME
`

func (s *session) readExceptions(schema *Schema) error {
	rows, err := s.tx.Query(exceptionsQuery)
	if err != nil {
		return err
	}
	defer rows.Close()

	for rows.Next() {
		var name string
		var message any
		if err := rows.Scan(&name, &message); err != nil {
			return err
		}
		name = strings.TrimSpace(name)
		schema.Exceptions[name] = &Exception{
			Name:    name,
			Message: asString(message),
		}
	}
	return rows.Err()
}
