package schema

import "testing"

func TestNormalizeExactNumericSubType(t *testing.T) {
	cases := []struct {
		name                      string
		fieldType, subType, scale int16
		want                      int16
	}{
		// Real case (CONSIGNADOPEDIDOS.CPE_TOTAL): INT64 scale -2 with a
		// NULL sub_type behaves exactly like NUMERIC(15,2) — normalize to 1.
		{"int64 scaled null subtype", FieldTypeInt64, 0, -2, 1},
		{"smallint scaled null subtype", FieldTypeSmallint, 0, -1, 1},
		{"integer scaled null subtype", FieldTypeInteger, 0, -1, 1},
		// Plain integers (scale 0) keep sub_type 0.
		{"plain integer", FieldTypeInteger, 0, 0, 0},
		// Explicit NUMERIC/DECIMAL stay as-is.
		{"numeric untouched", FieldTypeInt64, 1, -2, 1},
		{"decimal untouched", FieldTypeInteger, 2, -1, 2},
		// Non-integer types never normalize (e.g. BLOB sub_type 0 is binary).
		{"blob untouched", FieldTypeBlob, 0, -1, 0},
	}
	for _, c := range cases {
		if got := normalizeExactNumericSubType(c.fieldType, c.subType, c.scale); got != c.want {
			t.Errorf("%s: normalizeExactNumericSubType(%d, %d, %d) = %d, want %d",
				c.name, c.fieldType, c.subType, c.scale, got, c.want)
		}
	}
}
