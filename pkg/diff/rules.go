package diff

import (
	"fmt"

	"godbcompare/pkg/schema"
)

// classifyColumnChange handles a column that exists (by name) in both master
// and target tables. Physical type/size, nullability, computed expression,
// default value, collation and description are evaluated orthogonal to each
// other so multiple compatible adjustments apply in a single run.
func classifyColumnChange(tableName string, mc, tc *schema.Column, targetIsEmpty bool, p *Plan) {
	// Computed columns vs physical columns.
	if mc.ComputedSource != "" || tc.ComputedSource != "" {
		if mc.ComputedSource != "" && tc.ComputedSource != "" {
			if mc.ComputedSource != tc.ComputedSource {
				p.addChange(Change{
					Kind: KindColumnComputedAlter, Name: mc.Name, TableName: tableName, Column: retypedColumn(mc),
				})
			}
		} else {
			p.addWarning(Warning{
				Reason:     "cannot automatically convert between physical column and COMPUTED BY column",
				TableName:  tableName,
				ObjectName: mc.Name,
				MasterDef:  describeColumn(mc),
				TargetDef:  describeColumn(tc),
			})
		}
		if mc.Description != tc.Description {
			p.addChange(Change{
				Kind: KindColumnDescriptionUpdate, Name: mc.Name, TableName: tableName, Description: mc.Description,
			})
		}
		return
	}

	// Nullability transitions.
	if tc.NotNull && !mc.NotNull {
		p.addChange(Change{
			Kind: KindColumnNullFlagClear, Name: mc.Name, TableName: tableName,
		})
	} else if !tc.NotNull && mc.NotNull {
		if !targetIsEmpty && tc.HasNulls {
			p.addWarning(Warning{
				Reason:     "cannot set column to NOT NULL because target table contains NULL values",
				TableName:  tableName,
				ObjectName: mc.Name,
				MasterDef:  describeColumn(mc),
				TargetDef:  describeColumn(tc),
			})
		} else {
			p.addChange(Change{
				Kind: KindColumnNullFlagSet, Name: mc.Name, TableName: tableName,
			})
		}
	}

	// Physical datatype / size / scale / subtype comparison (independent of nullability).
	if !columnsEqualExceptNullability(mc, tc) {
		switch {
		case isSafeWidenExceptNullability(mc, tc):
			p.addChange(Change{
				Kind: KindColumnAlter, Name: mc.Name, TableName: tableName, Column: retypedColumn(mc),
			})

		case targetIsEmpty && mc.Scale == tc.Scale && isWidenOrEqualSize(mc, tc):
			p.addChange(Change{
				Kind: KindColumnAlter, Name: mc.Name, TableName: tableName, Column: retypedColumn(mc),
			})

		default:
			p.addWarning(Warning{
				Reason:     "column type/length/scale change is not a safe automatic widening",
				TableName:  tableName,
				ObjectName: mc.Name,
				MasterDef:  describeColumn(mc),
				TargetDef:  describeColumn(tc),
			})
		}
	} else if mc.CollationID != tc.CollationID {
		p.addWarning(Warning{
			Reason:     "column collation differs on target; not altered automatically on existing column",
			TableName:  tableName,
			ObjectName: mc.Name,
			MasterDef:  fmt.Sprintf("collation_id=%d (%s)", mc.CollationID, mc.CollationName),
			TargetDef:  fmt.Sprintf("collation_id=%d (%s)", tc.CollationID, tc.CollationName),
		})
	}

	// Default value updates (including clearing to NULL when master removed its DEFAULT).
	if mc.DefaultSource != tc.DefaultSource {
		p.addChange(Change{
			Kind: KindColumnDefaultUpdate, Name: mc.Name, TableName: tableName, Column: retypedColumn(mc),
		})
	}

	// Column description updates (including clearing to NULL when master removed its description).
	if mc.Description != tc.Description {
		p.addChange(Change{
			Kind: KindColumnDescriptionUpdate, Name: mc.Name, TableName: tableName, Description: mc.Description,
		})
	}
}

func retypedColumn(mc *schema.Column) *schema.Column {
	widened := *mc
	return &widened
}

func columnsEqualExceptNullability(mc, tc *schema.Column) bool {
	return mc.FieldType == tc.FieldType &&
		mc.SubType == tc.SubType &&
		sameLength(mc, tc) &&
		mc.Precision == tc.Precision &&
		mc.Scale == tc.Scale &&
		mc.CharSetID == tc.CharSetID
}

// sameLength compares column sizes in CHARACTERS for CHAR/VARCHAR, and in
// bytes for all other types.
func sameLength(mc, tc *schema.Column) bool {
	if isTextType(mc.FieldType) && isTextType(tc.FieldType) {
		return textLength(mc) == textLength(tc)
	}
	return mc.Length == tc.Length
}

func isTextType(t int16) bool {
	return t == schema.FieldTypeChar || t == schema.FieldTypeVarchar
}

func textLength(c *schema.Column) int16 {
	if c.CharLength > 0 {
		return c.CharLength
	}
	return c.Length
}

func isNumericSubType(subType int16) bool {
	return subType == 1 || subType == 2
}

// isSafeWidenExceptNullability reports whether changing tc's physical type to
// mc's is a non-destructive widening supported by Firebird 2.5's ALTER COLUMN TYPE:
//   - same charset and scale;
//   - same subtype (or NUMERIC <-> DECIMAL when storage widens or stays equal);
//   - size/precision non-decreasing within the same category, including
//     CHAR(n) -> VARCHAR(m) where m >= n, and SMALLINT -> INTEGER -> BIGINT.
func isSafeWidenExceptNullability(mc, tc *schema.Column) bool {
	sameSubType := mc.SubType == tc.SubType || (isNumericSubType(mc.SubType) && isNumericSubType(tc.SubType))
	if !sameSubType || mc.CharSetID != tc.CharSetID || mc.Scale != tc.Scale {
		return false
	}
	return isWidenOrEqualSize(mc, tc)
}

func isWidenOrEqualSize(mc, tc *schema.Column) bool {
	switch {
	case isTextType(mc.FieldType) && mc.FieldType == tc.FieldType:
		return textLength(mc) >= textLength(tc)
	case tc.FieldType == schema.FieldTypeChar && mc.FieldType == schema.FieldTypeVarchar:
		// Firebird 2.5 supports CHAR(n) -> VARCHAR(m) natively without data loss when m >= n.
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
	return fmt.Sprintf("type=%d subtype=%d len=%d charlen=%d prec=%d scale=%d charset=%d notnull=%v",
		c.FieldType, c.SubType, c.Length, c.CharLength, c.Precision, c.Scale, c.CharSetID, c.NotNull)
}

func domainsEqual(a, b *schema.Domain) bool {
	return a.FieldType == b.FieldType &&
		a.SubType == b.SubType &&
		a.Length == b.Length &&
		a.Precision == b.Precision &&
		a.Scale == b.Scale &&
		a.CharSetID == b.CharSetID &&
		a.CollationID == b.CollationID &&
		a.NotNull == b.NotNull &&
		a.DefaultSource == b.DefaultSource &&
		a.ValidationSource == b.ValidationSource
}

func describeDomain(d *schema.Domain) string {
	return fmt.Sprintf("type=%d subtype=%d len=%d prec=%d scale=%d charset=%d coll=%d notnull=%v default=%q check=%q",
		d.FieldType, d.SubType, d.Length, d.Precision, d.Scale, d.CharSetID, d.CollationID, d.NotNull, d.DefaultSource, d.ValidationSource)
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

func udfsEqual(a, b *schema.UDF) bool {
	if a.ModuleName != b.ModuleName || a.EntryPoint != b.EntryPoint ||
		a.ReturnArgument != b.ReturnArgument || len(a.Arguments) != len(b.Arguments) {
		return false
	}
	for i := range a.Arguments {
		aa, ba := a.Arguments[i], b.Arguments[i]
		if aa.Position != ba.Position || aa.Mechanism != ba.Mechanism ||
			aa.FieldType != ba.FieldType || aa.SubType != ba.SubType ||
			aa.Length != ba.Length || aa.Precision != ba.Precision ||
			aa.Scale != ba.Scale || aa.CharSetID != ba.CharSetID {
			return false
		}
	}
	return true
}
