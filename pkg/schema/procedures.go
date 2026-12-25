package schema

const proceduresQuery = `
SELECT p.RDB$PROCEDURE_NAME, p.RDB$PROCEDURE_SOURCE
FROM RDB$PROCEDURES p
WHERE (p.RDB$SYSTEM_FLAG = 0 OR p.RDB$SYSTEM_FLAG IS NULL)
ORDER BY p.RDB$PROCEDURE_NAME
`

const allProcedureParamsQuery = `
SELECT pp.RDB$PROCEDURE_NAME,
       pp.RDB$PARAMETER_NAME,
       pp.RDB$PARAMETER_TYPE,
       pp.RDB$PARAMETER_NUMBER,
       f.RDB$FIELD_TYPE,
       f.RDB$FIELD_SUB_TYPE,
       f.RDB$FIELD_LENGTH,
       f.RDB$FIELD_PRECISION,
       f.RDB$FIELD_SCALE,
       f.RDB$CHARACTER_LENGTH,
       f.RDB$CHARACTER_SET_ID
FROM RDB$PROCEDURE_PARAMETERS pp
JOIN RDB$PROCEDURES p ON p.RDB$PROCEDURE_NAME = pp.RDB$PROCEDURE_NAME
JOIN RDB$FIELDS f ON f.RDB$FIELD_NAME = pp.RDB$FIELD_SOURCE
WHERE (p.RDB$SYSTEM_FLAG = 0 OR p.RDB$SYSTEM_FLAG IS NULL)
ORDER BY pp.RDB$PROCEDURE_NAME, pp.RDB$PARAMETER_TYPE, pp.RDB$PARAMETER_NUMBER
`

func (s *session) readProcedures(schema *Schema) error {
	rows, err := s.tx.Query(proceduresQuery)
	if err != nil {
		return err
	}

	type rawProc struct {
		name       string
		sourceBlob any
	}
	var items []rawProc
	for rows.Next() {
		var r rawProc
		if err := rows.Scan(&r.name, &r.sourceBlob); err != nil {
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

	paramsByProc, err := s.readAllProcedureParams()
	if err != nil {
		return err
	}

	for _, r := range items {
		source, err := s.queryBlob(asBlobID(r.sourceBlob))
		if err != nil {
			return err
		}

		proc := &Procedure{Name: r.name, Source: source}
		for _, p := range paramsByProc[r.name] {
			if p.isInput {
				proc.InputParams = append(proc.InputParams, p.Parameter)
			} else {
				proc.OutputParams = append(proc.OutputParams, p.Parameter)
			}
		}
		schema.Procedures[r.name] = proc
	}
	return nil
}

type paramRow struct {
	Parameter
	isInput bool
}

func (s *session) readAllProcedureParams() (map[string][]paramRow, error) {
	rows, err := s.tx.Query(allProcedureParamsQuery)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string][]paramRow{}
	for rows.Next() {
		var procName, name string
		var paramType, number, fieldType, subType, length, precision, scale, charLength, charSetID any
		if err := rows.Scan(&procName, &name, &paramType, &number, &fieldType, &subType, &length,
			&precision, &scale, &charLength, &charSetID); err != nil {
			return nil, err
		}
		ft := asInt16(fieldType)
		sc := asInt16(scale)
		out[procName] = append(out[procName], paramRow{
			Parameter: Parameter{
				Name:       name,
				Position:   asInt16(number),
				FieldType:  ft,
				SubType:    normalizeExactNumericSubType(ft, asInt16(subType), sc),
				Length:     asInt16(length),
				Precision:  asInt16(precision),
				Scale:      sc,
				CharLength: asInt16(charLength),
				CharSetID:  asInt16(charSetID),
			},
			isInput: asInt16(paramType) == 0,
		})
	}
	return out, rows.Err()
}
