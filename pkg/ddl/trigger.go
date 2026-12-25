package ddl

import (
	"strconv"
	"strings"

	"godbcompare/pkg/schema"
)

// triggerDropDDL renders DROP TRIGGER for a trigger that exists on target
// but not on master (mirror-master policy, same as orphaned procedures).
func triggerDropDDL(name string) string {
	return "DROP TRIGGER " + quoteIdent(name) + ";"
}

// triggerDDL renders CREATE OR ALTER TRIGGER. Callers must only pass
// single-event triggers (t.MultiEvent == false) — see schema.Trigger and
// pkg/diff, which never emits a change for a multi-event trigger.
func triggerDDL(t *schema.Trigger) string {
	var b strings.Builder
	b.WriteString("CREATE OR ALTER TRIGGER " + quoteIdent(t.Name))
	if t.TableName != "" {
		b.WriteString(" FOR " + quoteIdent(t.TableName) + " ")
	} else {
		b.WriteString(" ")
	}
	if t.Active {
		b.WriteString("ACTIVE ")
	} else {
		b.WriteString("INACTIVE ")
	}
	header := strings.TrimSpace(t.Phase + " " + t.Event)
	if header != "" {
		b.WriteString(header + " ")
	}
	b.WriteString("POSITION " + strconv.Itoa(int(t.Sequence)) + "\n")
	b.WriteString(t.Source)
	b.WriteString(";")
	return b.String()
}
