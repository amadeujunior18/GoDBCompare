package schema

const domainsQuery = `
SELECT f.RDB$FIELD_NAME,
       f.RDB$FIELD_TYPE,
       f.RDB$FIELD_SUB_TYPE,
       f.RDB$FIELD_LENGTH,
       f.RDB$FIELD_PRECISION,
       f.RDB$FIELD_SCALE,
       f.RDB$CHARACTER_LENGTH,
       f.RDB$CHARACTER_SET_ID,
       f.RDB$COLLATION_ID,
       f.RDB$NULL_FLAG,
       f.RDB$DEFAULT_SOURCE,
       f.RDB$VALIDATION_SOURCE,
       f.RDB$COMPUTED_SOURCE
FROM RDB$FIELDS f
WHERE (f.RDB$SYSTEM_FLAG = 0 OR f.RDB$SYSTEM_FLAG IS NULL)
  AND f.RDB$FIELD_NAME NOT STARTING WITH 'RDB$'
ORDER BY f.RDB$FIELD_NAME
`

func (s *session) readDomains(schema *Schema) error {
	rows, err := s.tx.Query(domainsQuery)
	if err != nil {
		return err
	}
	defer rows.Close()

	for rows.Next() {
		var (
			name                                                        string
			fieldType, subType, length, precision, scale                any
			charLength, charSetID, collationID, nullFlag                any
			defaultSourceBlob, validationSourceBlob, computedSourceBlob any
		)
		if err := rows.Scan(&name, &fieldType, &subType, &length, &precision, &scale,
			&charLength, &charSetID, &collationID, &nullFlag,
			&defaultSourceBlob, &validationSourceBlob, &computedSourceBlob); err != nil {
			return err
		}

		defaultSource, err := s.queryBlob(asBlobID(defaultSourceBlob))
		if err != nil {
			return err
		}
		validationSource, err := s.queryBlob(asBlobID(validationSourceBlob))
		if err != nil {
			return err
		}
		computedSource, err := s.queryBlob(asBlobID(computedSourceBlob))
		if err != nil {
			return err
		}

		schema.Domains[name] = &Domain{
			Name:             name,
			FieldType:        asInt16(fieldType),
			SubType:          normalizeExactNumericSubType(asInt16(fieldType), asInt16(subType), asInt16(scale)),
			Length:           asInt16(length),
			Precision:        asInt16(precision),
			Scale:            asInt16(scale),
			CharLength:       asInt16(charLength),
			CharSetID:        asInt16(charSetID),
			CollationID:      asInt16(collationID),
			NotNull:          asBool(nullFlag),
			DefaultSource:    defaultSource,
			ValidationSource: validationSource,
			ComputedSource:   computedSource,
		}
	}
	return rows.Err()
}
