package schema

// generatorsQuery reads only generator names. Per policy this tool never
// alters the value of a generator that already exists on the target, so no
// current value is read here (see plan doc).
const generatorsQuery = `
SELECT RDB$GENERATOR_NAME
FROM RDB$GENERATORS
WHERE (RDB$SYSTEM_FLAG = 0 OR RDB$SYSTEM_FLAG IS NULL)
ORDER BY RDB$GENERATOR_NAME
`

func (s *session) readGenerators(schema *Schema) error {
	rows, err := s.tx.Query(generatorsQuery)
	if err != nil {
		return err
	}
	defer rows.Close()

	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return err
		}
		schema.Generators[name] = &Generator{Name: name}
	}
	return rows.Err()
}
