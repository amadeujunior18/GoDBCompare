package schema

import (
	"fmt"
	"strings"
)

const columnsQueryTemplate = `
SELECT rf.RDB$FIELD_NAME,
       rf.RDB$FIELD_POSITION,
       rf.RDB$NULL_FLAG,
       rf.RDB$DEFAULT_SOURCE,
       rf.RDB$DESCRIPTION,
       f.RDB$FIELD_NAME,
       f.RDB$SYSTEM_FLAG,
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
       f.RDB$COMPUTED_SOURCE
FROM RDB$RELATION_FIELDS rf
JOIN RDB$FIELDS f ON f.RDB$FIELD_NAME = rf.RDB$FIELD_SOURCE
WHERE rf.RDB$RELATION_NAME = %s
ORDER BY rf.RDB$FIELD_POSITION
`

func (s *session) readColumns(table *Table) error {
	query := fmt.Sprintf(columnsQueryTemplate, sqlLiteral(table.Name))
	rows, err := s.tx.Query(query)
	if err != nil {
		return err
	}
	defer rows.Close()

	for rows.Next() {
		var (
			fieldName, domainName                                    string
			position, rfNullFlag, domainSystemFlag                   any
			fieldType, subType, length, precision, scale             any
			charLength, charSetID, collationID, domainNullFlag       any
			rfDefaultSource, rfDescBlob                              any
			domainDefaultSource, computedSourceBlob                  any
		)
		if err := rows.Scan(&fieldName, &position, &rfNullFlag, &rfDefaultSource, &rfDescBlob,
			&domainName, &domainSystemFlag, &fieldType, &subType, &length, &precision,
			&scale, &charLength, &charSetID, &collationID, &domainNullFlag,
			&domainDefaultSource, &computedSourceBlob); err != nil {
			return err
		}

		rfDefault, err := s.queryBlob(asBlobID(rfDefaultSource))
		if err != nil {
			return err
		}
		desc, err := s.queryBlob(asBlobID(rfDescBlob))
		if err != nil {
			return err
		}
		domainDefault, err := s.queryBlob(asBlobID(domainDefaultSource))
		if err != nil {
			return err
		}
		computedSource, err := s.queryBlob(asBlobID(computedSourceBlob))
		if err != nil {
			return err
		}

		col := &Column{
			Name:           fieldName,
			Description:    desc,
			Position:       asInt16(position),
			NotNull:        asBool(rfNullFlag) || asBool(domainNullFlag),
			ComputedSource: computedSource,
			DomainName:     domainName,
			// Implicit per-column domains (created for an inline column type
			// declaration rather than a reusable named domain) are NOT
			// flagged via RDB$SYSTEM_FLAG in RDB$FIELDS — Firebird gives
			// them RDB$SYSTEM_FLAG=0 just like real user domains. The only
			// reliable signal is the naming convention: auto-generated
			// domains are always named "RDB$<n>".
			DomainIsSystem: asBool(domainSystemFlag) || strings.HasPrefix(domainName, "RDB$"),
			FieldType:      asInt16(fieldType),
			SubType:        normalizeExactNumericSubType(asInt16(fieldType), asInt16(subType), asInt16(scale)),
			Length:         asInt16(length),
			Precision:      asInt16(precision),
			Scale:          asInt16(scale),
			CharLength:     asInt16(charLength),
			CharSetID:      asInt16(charSetID),
			CollationID:    asInt16(collationID),
		}
		if rfDefault != "" {
			col.DefaultSource = rfDefault
		} else {
			col.DefaultSource = domainDefault
		}

		table.Columns[col.Name] = col
		table.ColumnOrder = append(table.ColumnOrder, col.Name)
	}
	return rows.Err()
}
