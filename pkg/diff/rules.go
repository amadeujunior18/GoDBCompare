package diff

import (
	"fmt"

	"godbcompare/pkg/schema"
)

// classifyColumnChange handles a column that exists (by name) in both
// master and target tables but whose definition might differ. targetIsEmpty
// reports whether the target's table currently has zero rows.
//
// Type/length/nullability and DEFAULT are classified independently: a
// column can have an identical type but a different DEFAULT (or vice
// versa), and DEFAULT differences are never applied automatically (there is
// no clean Firebird 2.5 DSQL to change just a column's default in place —
// see pkg/ddl), only warned about.
func classifyColumnChange(tableName string, mc, tc *schema.Column, targetIsEmpty bool, p *Plan) {
	sameType := columnsEqual(mc, tc)
	sameDefault := mc.DefaultSource == tc.DefaultSource

	if tc.NotNull && !mc.NotNull {
		p.addChange(Change{
			Kind: KindColumnNullFlagClear, Name: mc.Name, TableName: tableName,
		})
	}
	if !tc.NotNull && mc.NotNull {
		p.addChange(Change{
			Kind: KindColumnNullFlagSet, Name: mc.Name, TableName: tableName,
		})
	}

	if !sameType && !(tc.NotNull && !mc.NotNull && columnsEqualExceptNullability(mc, tc)) {
		switch {
		case isSafeWiden(mc, tc):
			p.addChange(Change{
				Kind: KindColumnAlter, Name: mc.Name, TableName: tableName, Column: retypedColumn(mc),
			})

		case targetIsEmpty && !(mc.NotNull && !tc.NotNull) && mc.Scale == tc.Scale && isWidenOrEqualSize(mc, tc):
			p.addChange(Change{
				Kind: KindColumnAlter, Name: mc.Name, TableName: tableName, Column: retypedColumn(mc),
			})

		default:
			p.addWarning(Warning{
				Reason:     "column type/length/nullability change is not a safe automatic widening",
				TableName:  tableName,
				ObjectName: mc.Name,
				MasterDef:  describeColumn(mc),
				TargetDef:  describeColumn(tc),
			})
		}
	}

	if !sameDefault && mc.DefaultSource != "" {
		p.addChange(Change{
			Kind: KindColumnDefaultUpdate, Name: mc.Name, TableName: tableName, Column: retypedColumn(mc),
		})
	}

	if mc.Description != tc.Description && mc.Description != "" {
		p.addChange(Change{
			Kind: KindColumnDescriptionUpdate, Name: mc.Name, TableName: tableName, Description: mc.Description,
		})
	}
}

// retypedColumn copies master's column definition for use in a ColumnAlter
// change (pkg/ddl renders this as ALTER TABLE ... ALTER COLUMN ... TYPE ...).
func retypedColumn(mc *schema.Column) *schema.Column {
	widened := *mc
	return &widened
}

func columnsEqual(mc, tc *schema.Column) bool {
	return columnsEqualExceptNullability(mc, tc) && mc.NotNull == tc.NotNull
}

func columnsEqualExceptNullability(mc, tc *schema.Column) bool {
	sameSubType := mc.SubType == tc.SubType || (isNumericSubType(mc.SubType) && isNumericSubType(tc.SubType))
	return mc.FieldType == tc.FieldType &&
		sameSubType &&
		sameLength(mc, tc) &&
		mc.Precision == tc.Precision &&
		mc.Scale == tc.Scale &&
		mc.CharSetID == tc.CharSetID
}

// sameLength compares column sizes. For CHAR/VARCHAR the comparison is in
// CHARACTERS, not bytes: DDL can only ever express a character count, and
// legacy masters carry byte lengths that no DDL can reproduce (found live:
// VARCHAR(20) charset NONE with RDB$FIELD_LENGTH=22 but CHARACTER_LENGTH=20
// — comparing bytes re-emits a no-op ALTER forever).
func sameLength(mc, tc *schema.Column) bool {
	if isTextType(mc.FieldType) && isTextType(tc.FieldType) {
		return textLength(mc) == textLength(tc)
	}
	return mc.Length == tc.Length
}

func isTextType(t int16) bool {
	return t == schema.FieldTypeChar || t == schema.FieldTypeVarchar
}

// textLength is the column's length in characters, falling back to the byte
// length for very old metadata that lacks RDB$CHARACTER_LENGTH.
func textLength(c *schema.Column) int16 {
	if c.CharLength > 0 {
		return c.CharLength
	}
	return c.Length
}

func isNumericSubType(subType int16) bool {
	return subType == 1 || subType == 2
}

// isSafeWiden reports whether moving target's column definition to match
// master's is a non-destructive widening:
//   - same base type/subtype/charset/scale, only length or precision
//     increasing, or
//   - a same-scale integer widening (SMALLINT -> INTEGER -> BIGINT).
//
// NOT NULL is only ever "added" when target is already NOT NULL too — this
// never flips a nullable column to NOT NULL, since that can fail against
// existing rows containing nulls (see plan doc).
func isSafeWiden(mc, tc *schema.Column) bool {
	if mc.NotNull && !tc.NotNull {
		return false
	}
	// NUMERIC (1) vs DECIMAL (2) is not a category change — e.g. NUMERIC(4,1)
	// -> DECIMAL(4,1) is just SMALLINT -> INTEGER storage, a plain integer
	// widening — so tolerate it the same way columnsEqualExceptNullability
	// does; isWidenOrEqualSize below still rejects any narrowing.
	sameSubType := mc.SubType == tc.SubType || (isNumericSubType(mc.SubType) && isNumericSubType(tc.SubType))
	if !sameSubType || mc.CharSetID != tc.CharSetID || mc.Scale != tc.Scale {
		return false
	}
	return isWidenOrEqualSize(mc, tc)
}

// isWidenOrEqualSize reports whether mc's size/precision is >= tc's within
// the same type category (same exact type, or two integer types) — never
// narrowing, and never crossing into a fundamentally different category
// (e.g. character <-> numeric). Firebird's ALTER COLUMN ... TYPE only ever
// supports this direction, confirmed against a live Firebird 2.5 instance,
// regardless of whether the table has any rows.
func isWidenOrEqualSize(mc, tc *schema.Column) bool {
	switch {
	case isTextType(mc.FieldType) && mc.FieldType == tc.FieldType:
		return textLength(mc) >= textLength(tc)
	case mc.FieldType == tc.FieldType:
		return mc.Length >= tc.Length && mc.Precision >= tc.Precision
	case isIntegerType(mc.FieldType) && isIntegerType(tc.FieldType):
		return integerRank(mc.FieldType) >= integerRank(tc.FieldType)
	default:
		return false
	}
}

func isIntegerType(t int16) bool {
	switch t {
	case schema.FieldTypeSmallint, schema.FieldTypeInteger, schema.FieldTypeInt64:
		return true
	}
	return false
}

func integerRank(t int16) int {
	switch t {
	case schema.FieldTypeSmallint:
		return 1
	case schema.FieldTypeInteger:
		return 2
	case schema.FieldTypeInt64:
		return 3
	}
	return 0
}

func describeColumn(c *schema.Column) string {
	return fmt.Sprintf("type=%d subtype=%d len=%d prec=%d scale=%d charset=%d notnull=%v",
		c.FieldType, c.SubType, c.Length, c.Precision, c.Scale, c.CharSetID, c.NotNull)
}

func domainsEqual(a, b *schema.Domain) bool {
	return a.FieldType == b.FieldType &&
		a.SubType == b.SubType &&
		a.Length == b.Length &&
		a.Precision == b.Precision &&
		a.Scale == b.Scale &&
		a.CharSetID == b.CharSetID &&
		a.NotNull == b.NotNull &&
		a.DefaultSource == b.DefaultSource &&
		a.ValidationSource == b.ValidationSource
}

func describeDomain(d *schema.Domain) string {
	return fmt.Sprintf("type=%d subtype=%d len=%d prec=%d scale=%d charset=%d notnull=%v default=%q check=%q",
		d.FieldType, d.SubType, d.Length, d.Precision, d.Scale, d.CharSetID, d.NotNull, d.DefaultSource, d.ValidationSource)
}

func paramsEqual(a, b []schema.Parameter) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Name != b[i].Name ||
			a[i].FieldType != b[i].FieldType ||
			a[i].SubType != b[i].SubType ||
			a[i].Length != b[i].Length ||
			a[i].Precision != b[i].Precision ||
			a[i].Scale != b[i].Scale ||
			a[i].CharSetID != b[i].CharSetID {
			return false
		}
	}
	return true
}
