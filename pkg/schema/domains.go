package schema

import "strings"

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
       col.RDB$COLLATION_NAME,
       f.RDB$NULL_FLAG,
       f.RDB$DEFAULT_SOURCE,
       f.RDB$VALIDATION_SOURCE,
       f.RDB$COMPUTED_SOURCE
FROM RDB$FIELDS f
LEFT JOIN RDB$COLLATIONS col
       ON col.RDB$CHARACTER_SET_ID = f.RDB$CHARACTER_SET_ID
      AND col.RDB$COLLATION_ID = f.RDB$COLLATION_ID
      AND COALESCE(f.RDB$COLLATION_ID, 0) > 0
WHERE (f.RDB$SYSTEM_FLAG = 0 OR f.RDB$SYSTEM_FLAG IS NULL)
  AND f.RDB$FIELD_NAME NOT STARTING WITH 'RDB$'
ORDER BY f.RDB$FIELD_NAME
`

func (s *session) readDomains(schema *Schema) error {
	rows, err := s.tx.Query(domainsQuery)
	if err != nil {
		return err
	}

	type rawDomain struct {
		name                                                        string
		fieldType, subType, length, precision, scale                any
		charLength, charSetID, collationID, collationName, nullFlag any
		defaultSourceBlob, validationSourceBlob, computedSourceBlob any
	}
	var items []rawDomain
	for rows.Next() {
		var r rawDomain
		if err := rows.Scan(&r.name, &r.fieldType, &r.subType, &r.length, &r.precision, &r.scale,
			&r.charLength, &r.charSetID, &r.collationID, &r.collationName, &r.nullFlag,
			&r.defaultSourceBlob, &r.validationSourceBlob, &r.computedSourceBlob); err != nil {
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
		defaultSource, err := s.queryBlob(asBlobID(r.defaultSourceBlob))
		if err != nil {
			return err
		}
		validationSource, err := s.queryBlob(asBlobID(r.validationSourceBlob))
		if err != nil {
			return err
		}
		computedSource, err := s.queryBlob(asBlobID(r.computedSourceBlob))
		if err != nil {
			return err
		}

		ft := asInt16(r.fieldType)
		sc := asInt16(r.scale)
		schema.Domains[r.name] = &Domain{
			Name:             r.name,
			FieldType:        ft,
			SubType:          normalizeExactNumericSubType(ft, asInt16(r.subType), sc),
			Length:           asInt16(r.length),
			Precision:        asInt16(r.precision),
			Scale:            sc,
			CharLength:       asInt16(r.charLength),
			CharSetID:        asInt16(r.charSetID),
			CollationID:      normalizeCollationID(asInt16(r.collationID)),
			CollationName:    strings.TrimSpace(asString(r.collationName)),
			NotNull:          asBool(r.nullFlag),
			DefaultSource:    defaultSource,
			ValidationSource: validationSource,
			ComputedSource:   computedSource,
		}
	}
	return nil
}
