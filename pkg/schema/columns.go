package schema

import "strings"

const allColumnsQuery = `
SELECT rf.RDB$RELATION_NAME,
       rf.RDB$FIELD_NAME,
       rf.RDB$FIELD_POSITION,
       rf.RDB$NULL_FLAG,
       rf.RDB$DEFAULT_SOURCE,
       rf.RDB$DESCRIPTION,
       COALESCE(rf.RDB$COLLATION_ID, f.RDB$COLLATION_ID),
       col.RDB$COLLATION_NAME,
       f.RDB$FIELD_NAME,
       f.RDB$SYSTEM_FLAG,
       f.RDB$FIELD_TYPE,
       f.RDB$FIELD_SUB_TYPE,
       f.RDB$FIELD_LENGTH,
       f.RDB$FIELD_PRECISION,
       f.RDB$FIELD_SCALE,
       f.RDB$CHARACTER_LENGTH,
       f.RDB$CHARACTER_SET_ID,
       f.RDB$NULL_FLAG,
       f.RDB$DEFAULT_SOURCE,
       f.RDB$COMPUTED_SOURCE
FROM RDB$RELATION_FIELDS rf
JOIN RDB$RELATIONS r ON r.RDB$RELATION_NAME = rf.RDB$RELATION_NAME
JOIN RDB$FIELDS f ON f.RDB$FIELD_NAME = rf.RDB$FIELD_SOURCE
LEFT JOIN RDB$COLLATIONS col
       ON col.RDB$CHARACTER_SET_ID = f.RDB$CHARACTER_SET_ID
      AND col.RDB$COLLATION_ID = COALESCE(rf.RDB$COLLATION_ID, f.RDB$COLLATION_ID)
      AND COALESCE(rf.RDB$COLLATION_ID, f.RDB$COLLATION_ID, 0) > 0
WHERE (r.RDB$SYSTEM_FLAG = 0 OR r.RDB$SYSTEM_FLAG IS NULL)
  AND r.RDB$VIEW_BLR IS NULL
ORDER BY rf.RDB$RELATION_NAME, rf.RDB$FIELD_POSITION
`

type rawColumnRow struct {
	tableName, fieldName, domainName                   string
	position, rfNullFlag, domainSystemFlag             any
	collationID, collationName                         any
	fieldType, subType, length, precision, scale       any
	charLength, charSetID, domainNullFlag              any
	rfDefaultSource, rfDescBlob                        any
	domainDefaultSource, computedSourceBlob            any
}

// readAllColumns fetches every user table column in a single batch query,
// eliminating one round-trip per table.
func (s *session) readAllColumns(schema *Schema) error {
	rows, err := s.tx.Query(allColumnsQuery)
	if err != nil {
		return err
	}

	var items []rawColumnRow
	for rows.Next() {
		var r rawColumnRow
		if err := rows.Scan(
			&r.tableName, &r.fieldName, &r.position, &r.rfNullFlag,
			&r.rfDefaultSource, &r.rfDescBlob, &r.collationID, &r.collationName,
			&r.domainName, &r.domainSystemFlag, &r.fieldType, &r.subType,
			&r.length, &r.precision, &r.scale, &r.charLength, &r.charSetID,
			&r.domainNullFlag, &r.domainDefaultSource, &r.computedSourceBlob,
		); err != nil {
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
		table, ok := schema.Tables[r.tableName]
		if !ok {
			continue
		}
		rfDefault, err := s.queryBlob(asBlobID(r.rfDefaultSource))
		if err != nil {
			return err
		}
		desc, err := s.queryBlob(asBlobID(r.rfDescBlob))
		if err != nil {
			return err
		}
		domainDefault, err := s.queryBlob(asBlobID(r.domainDefaultSource))
		if err != nil {
			return err
		}
		computedSource, err := s.queryBlob(asBlobID(r.computedSourceBlob))
		if err != nil {
			return err
		}

		ft := asInt16(r.fieldType)
		sc := asInt16(r.scale)
		col := &Column{
			Name:           r.fieldName,
			Description:    desc,
			Position:       asInt16(r.position),
			NotNull:        asBool(r.rfNullFlag) || asBool(r.domainNullFlag),
			ComputedSource: computedSource,
			DomainName:     r.domainName,
			DomainIsSystem: asBool(r.domainSystemFlag) || strings.HasPrefix(r.domainName, "RDB$"),
			FieldType:      ft,
			SubType:        normalizeExactNumericSubType(ft, asInt16(r.subType), sc),
			Length:         asInt16(r.length),
			Precision:      asInt16(r.precision),
			Scale:          sc,
			CharLength:     asInt16(r.charLength),
			CharSetID:      asInt16(r.charSetID),
			CollationID:    normalizeCollationID(asInt16(r.collationID)),
			CollationName:  strings.TrimSpace(asString(r.collationName)),
		}
		if rfDefault != "" {
			col.DefaultSource = rfDefault
		} else {
			col.DefaultSource = domainDefault
		}

		table.Columns[col.Name] = col
		table.ColumnOrder = append(table.ColumnOrder, col.Name)
	}
	return nil
}
