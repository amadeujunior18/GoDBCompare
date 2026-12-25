package schema

import "testing"

func TestDecodeTriggerType(t *testing.T) {
	cases := []struct {
		raw   int16
		phase string
		event string
		multi bool
	}{
		{1, "BEFORE", "INSERT", false},
		{2, "AFTER", "INSERT", false},
		{3, "BEFORE", "UPDATE", false},
		{4, "AFTER", "UPDATE", false},
		{5, "BEFORE", "DELETE", false},
		{6, "AFTER", "DELETE", false},
		// Multi-event positional encoding (e1 + e2*8 + e3*32), verified
		// against the well-known Firebird 2.5 value table.
		{17, "BEFORE", "INSERT OR UPDATE", true},
		{18, "AFTER", "INSERT OR UPDATE", true},
		{25, "BEFORE", "INSERT OR DELETE", true},
		{26, "AFTER", "INSERT OR DELETE", true},
		{27, "BEFORE", "UPDATE OR DELETE", true},
		{28, "AFTER", "UPDATE OR DELETE", true},
		{113, "BEFORE", "INSERT OR UPDATE OR DELETE", true},
		{114, "AFTER", "INSERT OR UPDATE OR DELETE", true},
		// Database-level triggers.
		{8192, "", "ON CONNECT", false},
		{8193, "", "ON DISCONNECT", false},
	}
	for _, c := range cases {
		phase, event, multi := decodeTriggerType(c.raw)
		if phase != c.phase || event != c.event || multi != c.multi {
			t.Errorf("decodeTriggerType(%d) = (%q, %q, %v), want (%q, %q, %v)",
				c.raw, phase, event, multi, c.phase, c.event, c.multi)
		}
	}
}
