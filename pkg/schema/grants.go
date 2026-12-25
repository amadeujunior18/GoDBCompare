package schema

import "strings"

const grantsQuery = `
SELECT rdb$privilege, rdb$relation_name, rdb$user
FROM rdb$user_privileges
WHERE rdb$object_type IN (0, 1, 2, 5)
  AND rdb$user IS NOT NULL
ORDER BY rdb$relation_name, rdb$user, rdb$privilege
`

func (s *session) readGrants(schema *Schema) error {
	rows, err := s.tx.Query(grantsQuery)
	if err != nil {
		return err
	}
	defer rows.Close()

	for rows.Next() {
		var rawPriv, objectName, userOrRole string
		if err := rows.Scan(&rawPriv, &objectName, &userOrRole); err != nil {
			return err
		}

		priv := decodePrivilege(rawPriv)
		if priv == "" {
			continue
		}

		key := priv + "|" + objectName + "|" + userOrRole
		schema.Grants[key] = &Grant{
			Privilege:  priv,
			ObjectName: objectName,
			UserOrRole: userOrRole,
		}
	}
	return rows.Err()
}

func decodePrivilege(priv string) string {
	switch strings.TrimSpace(priv) {
	case "S":
		return "SELECT"
	case "I":
		return "INSERT"
	case "U":
		return "UPDATE"
	case "D":
		return "DELETE"
	case "X":
		return "EXECUTE"
	case "R":
		return "REFERENCES"
	default:
		return priv
	}
}
