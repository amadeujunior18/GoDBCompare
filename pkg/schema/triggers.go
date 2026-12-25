package schema

import "strings"

const triggersQuery = `
SELECT t.RDB$TRIGGER_NAME, t.RDB$RELATION_NAME, t.RDB$TRIGGER_SEQUENCE, t.RDB$TRIGGER_TYPE,
       t.RDB$TRIGGER_INACTIVE, t.RDB$TRIGGER_SOURCE
FROM RDB$TRIGGERS t
WHERE (t.RDB$SYSTEM_FLAG = 0 OR t.RDB$SYSTEM_FLAG IS NULL)
ORDER BY t.RDB$TRIGGER_SEQUENCE, t.RDB$TRIGGER_NAME
`

func (s *session) readTriggers(schema *Schema) error {
	rows, err := s.tx.Query(triggersQuery)
	if err != nil {
		return err
	}

	type rawTrigger struct {
		name, tableName             any
		sequence, rawType, inactive any
		sourceBlob                  any
	}
	var items []rawTrigger
	for rows.Next() {
		var r rawTrigger
		if err := rows.Scan(&r.name, &r.tableName, &r.sequence, &r.rawType, &r.inactive, &r.sourceBlob); err != nil {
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

		rawType := asInt16(r.rawType)
		phase, event, multi := decodeTriggerType(rawType)

		name := asString(r.name)
		schema.Triggers[name] = &Trigger{
			Name:       name,
			TableName:  asString(r.tableName),
			Active:     !asBool(r.inactive),
			Sequence:   asInt16(r.sequence),
			RawType:    rawType,
			Phase:      phase,
			Event:      event,
			MultiEvent: multi,
			Source:     source,
		}
	}
	return nil
}

// decodeTriggerType decodes single-event (1..6), multi-event and
// database-level RDB$TRIGGER_TYPE encodings in Firebird 2.5.
//
// Multi-event DML triggers are NOT a bitmask: the encoding is positional,
// TYPE = e1 + e2*8 + e3*32, where e1 is the usual single-event code (1..6,
// odd=BEFORE / even=AFTER) and e2/e3 are the extra events coded 1=INSERT,
// 2=UPDATE, 3=DELETE (0 = absent). Verified against the well-known FB 2.5
// value table: 17=BEFORE INSERT OR UPDATE, 18=AFTER INSERT OR UPDATE,
// 25=BEFORE INSERT OR DELETE, 27=BEFORE UPDATE OR DELETE,
// 113=BEFORE INSERT OR UPDATE OR DELETE, 114=AFTER I/U/D.
func decodeTriggerType(rawType int16) (phase, event string, multiEvent bool) {
	switch rawType {
	case 8192:
		return "", "ON CONNECT", false
	case 8193:
		return "", "ON DISCONNECT", false
	case 8194:
		return "", "ON TRANSACTION START", false
	case 8195:
		return "", "ON TRANSACTION COMMIT", false
	case 8196:
		return "", "ON TRANSACTION ROLLBACK", false
	}

	e1 := rawType & 7
	if rawType < 1 || e1 < 1 || e1 > 6 {
		return "", "", true // unknown encoding — never guess an event header
	}

	if e1%2 == 1 {
		phase = "BEFORE"
	} else {
		phase = "AFTER"
	}

	eventName := func(code int16) string {
		switch code {
		case 1:
			return "INSERT"
		case 2:
			return "UPDATE"
		case 3:
			return "DELETE"
		}
		return ""
	}

	events := []string{eventName((e1-1)/2 + 1)}
	if e2 := (rawType >> 3) & 3; e2 != 0 {
		events = append(events, eventName(e2))
	}
	if e3 := (rawType >> 5) & 3; e3 != 0 {
		events = append(events, eventName(e3))
	}

	return phase, strings.Join(events, " OR "), len(events) > 1
}
