package schema

import "strings"

const udfsQuery = `
SELECT f.RDB$FUNCTION_NAME, f.RDB$MODULE_NAME, f.RDB$ENTRYPOINT, f.RDB$RETURN_ARGUMENT
FROM RDB$FUNCTIONS f
WHERE (f.RDB$SYSTEM_FLAG = 0 OR f.RDB$SYSTEM_FLAG IS NULL)
ORDER BY f.RDB$FUNCTION_NAME
`

const allUDFArgumentsQuery = `
SELECT fa.RDB$FUNCTION_NAME,
       fa.RDB$ARGUMENT_POSITION,
       fa.RDB$MECHANISM,
       fa.RDB$FIELD_TYPE,
       fa.RDB$FIELD_SUB_TYPE,
       fa.RDB$FIELD_LENGTH,
       fa.RDB$FIELD_PRECISION,
       fa.RDB$FIELD_SCALE,
       fa.RDB$CHARACTER_LENGTH,
       fa.RDB$CHARACTER_SET_ID
FROM RDB$FUNCTION_ARGUMENTS fa
JOIN RDB$FUNCTIONS f ON f.RDB$FUNCTION_NAME = fa.RDB$FUNCTION_NAME
WHERE (f.RDB$SYSTEM_FLAG = 0 OR f.RDB$SYSTEM_FLAG IS NULL)
ORDER BY fa.RDB$FUNCTION_NAME, fa.RDB$ARGUMENT_POSITION
`

func (s *session) readUDFs(schema *Schema) error {
	rows, err := s.tx.Query(udfsQuery)
	if err != nil {
		return err
	}

	var udfs []*UDF
	for rows.Next() {
		var name string
		var moduleName, entryPoint, returnArg any
		if err := rows.Scan(&name, &moduleName, &entryPoint, &returnArg); err != nil {
			rows.Close()
			return err
		}
		udfs = append(udfs, &UDF{
			Name:           strings.TrimSpace(name),
			ModuleName:     strings.TrimSpace(asString(moduleName)),
			EntryPoint:     strings.TrimSpace(asString(entryPoint)),
			ReturnArgument: asInt16(returnArg),
		})
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	if len(udfs) == 0 {
		return nil
	}

	argsByUDF, err := s.readAllUDFArguments()
	if err != nil {
		return err
	}

	for _, u := range udfs {
		u.Arguments = argsByUDF[u.Name]
		schema.UDFs[u.Name] = u
	}
	return nil
}

func (s *session) readAllUDFArguments() (map[string][]UDFArgument, error) {
	rows, err := s.tx.Query(allUDFArgumentsQuery)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string][]UDFArgument{}
	for rows.Next() {
		var fnName string
		var pos, mech, fieldType, subType, length, precision, scale, charLength, charSetID any
		if err := rows.Scan(&fnName, &pos, &mech, &fieldType, &subType, &length,
			&precision, &scale, &charLength, &charSetID); err != nil {
			return nil, err
		}
		fnName = strings.TrimSpace(fnName)
		ft := asInt16(fieldType)
		sc := asInt16(scale)
		out[fnName] = append(out[fnName], UDFArgument{
			Position:   asInt16(pos),
			Mechanism:  asInt16(mech),
			FieldType:  ft,
			SubType:    normalizeExactNumericSubType(ft, asInt16(subType), sc),
			Length:     asInt16(length),
			Precision:  asInt16(precision),
			Scale:      sc,
			CharLength: asInt16(charLength),
			CharSetID:  asInt16(charSetID),
		})
	}
	return out, rows.Err()
}
