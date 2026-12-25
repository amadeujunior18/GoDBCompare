package schema

import "strings"

const grantsQuery = `
SELECT p.RDB$PRIVILEGE,
       p.RDB$RELATION_NAME,
       p.RDB$USER,
       p.RDB$OBJECT_TYPE,
       p.RDB$USER_TYPE,
       p.RDB$FIELD_NAME,
       p.RDB$GRANT_OPTION
FROM RDB$USER_PRIVILEGES p
WHERE p.RDB$OBJECT_TYPE IN (0, 1, 5, 13)
  AND p.RDB$USER IS NOT NULL
  AND p.RDB$RELATION_NAME NOT STARTING WITH 'RDB$'
  AND p.RDB$RELATION_NAME NOT STARTING WITH 'MON$'
  AND NOT (p.RDB$USER = 'SYSDBA' AND COALESCE(p.RDB$GRANTOR, 'SYSDBA') = 'SYSDBA')
ORDER BY p.RDB$RELATION_NAME, p.RDB$USER, p.RDB$PRIVILEGE, p.RDB$FIELD_NAME
`

func (s *session) readGrants(schema *Schema) error {
	rows, err := s.tx.Query(grantsQuery)
	if err != nil {
		return err
	}
	defer rows.Close()

	for rows.Next() {
		var rawPriv, objectName, userOrRole string
		var objType, userType, fieldName, grantOption any
		if err := rows.Scan(&rawPriv, &objectName, &userOrRole, &objType, &userType, &fieldName, &grantOption); err != nil {
			return err
		}

		priv := decodePrivilege(rawPriv)
		if priv == "" {
			continue
		}

		g := &Grant{
			Privilege:       priv,
			ObjectName:      strings.TrimSpace(objectName),
			ObjectType:      asInt16(objType),
			UserOrRole:      strings.TrimSpace(userOrRole),
			UserType:        asInt16(userType),
			FieldName:       strings.TrimSpace(asString(fieldName)),
			WithGrantOption: asBool(grantOption),
		}
		schema.Grants[g.Key()] = g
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
	case "M":
		return "MEMBER OF"
	default:
		return ""
	}
}
