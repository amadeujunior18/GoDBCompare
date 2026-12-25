package schema

import "fmt"

const proceduresQuery = `
SELECT p.RDB$PROCEDURE_NAME, p.RDB$PROCEDURE_SOURCE
FROM RDB$PROCEDURES p
WHERE (p.RDB$SYSTEM_FLAG = 0 OR p.RDB$SYSTEM_FLAG IS NULL)
ORDER BY p.RDB$PROCEDURE_NAME
`

const procedureParamsQueryTemplate = `
SELECT pp.RDB$PARAMETER_NAME, pp.RDB$PARAMETER_TYPE, pp.RDB$PARAMETER_NUMBER,
       f.RDB$FIELD_TYPE, f.RDB$FIELD_SUB_TYPE, f.RDB$FIELD_LENGTH,
       f.RDB$FIELD_PRECISION, f.RDB$FIELD_SCALE, f.RDB$CHARACTER_LENGTH, f.RDB$CHARACTER_SET_ID
FROM RDB$PROCEDURE_PARAMETERS pp
JOIN RDB$FIELDS f ON f.RDB$FIELD_NAME = pp.RDB$FIELD_SOURCE
WHERE pp.RDB$PROCEDURE_NAME = %s
ORDER BY pp.RDB$PARAMETER_TYPE, pp.RDB$PARAMETER_NUMBER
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

	for _, r := range items {
		source, err := s.queryBlob(asBlobID(r.sourceBlob))
		if err != nil {
			return err
		}

		params, err := s.readProcedureParams(r.name)
		if err != nil {
			return err
		}

		proc := &Procedure{Name: r.name, Source: source}
		for _, p := range params {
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

func (s *session) readProcedureParams(procName string) ([]paramRow, error) {
	query := fmt.Sprintf(procedureParamsQueryTemplate, sqlLiteral(procName))
	rows, err := s.tx.Query(query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var params []paramRow
	for rows.Next() {
		var name string
		var paramType, number, fieldType, subType, length, precision, scale, charLength, charSetID any
		if err := rows.Scan(&name, &paramType, &number, &fieldType, &subType, &length,
			&precision, &scale, &charLength, &charSetID); err != nil {
			return nil, err
		}
		params = append(params, paramRow{
			Parameter: Parameter{
				Name:       name,
				Position:   asInt16(number),
				FieldType:  asInt16(fieldType),
				SubType:    normalizeExactNumericSubType(asInt16(fieldType), asInt16(subType), asInt16(scale)),
				Length:     asInt16(length),
				Precision:  asInt16(precision),
				Scale:      asInt16(scale),
				CharLength: asInt16(charLength),
				CharSetID:  asInt16(charSetID),
			},
			isInput: asInt16(paramType) == 0,
		})
	}
	return params, rows.Err()
}
