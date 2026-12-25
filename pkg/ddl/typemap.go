package ddl

import (
	"fmt"
	"strings"

	"godbcompare/pkg/schema"
)

// charsetNames maps RDB$CHARACTER_SET_ID to its name, as read from
// RDB$CHARACTER_SETS on a live Firebird 2.5 instance.
var charsetNames = map[int16]string{
	0: "NONE", 1: "OCTETS", 2: "ASCII", 3: "UNICODE_FSS", 4: "UTF8",
	5: "SJIS_0208", 6: "EUCJ_0208", 9: "DOS737", 10: "DOS437", 11: "DOS850",
	12: "DOS865", 13: "DOS860", 14: "DOS863", 15: "DOS775", 16: "DOS858",
	17: "DOS862", 18: "DOS864", 19: "NEXT", 21: "ISO8859_1", 22: "ISO8859_2",
	23: "ISO8859_3", 34: "ISO8859_4", 35: "ISO8859_5", 36: "ISO8859_6",
	37: "ISO8859_7", 38: "ISO8859_8", 39: "ISO8859_9", 40: "ISO8859_13",
	44: "KSC_5601", 45: "DOS852", 46: "DOS857", 47: "DOS861", 48: "DOS866",
	49: "DOS869", 50: "CYRL", 51: "WIN1250", 52: "WIN1251", 53: "WIN1252",
	54: "WIN1253", 55: "WIN1254", 56: "BIG_5", 57: "GB_2312", 58: "WIN1255",
	59: "WIN1256", 60: "WIN1257", 63: "KOI8R", 64: "KOI8U", 65: "WIN1258",
	66: "TIS620", 67: "GBK", 68: "CP943C", 69: "GB18030",
}

// fallbackCollations resolves common (CharSetID, CollationID) pairs for
// hand-built unit-test fixtures that do not populate CollationName from
// RDB$COLLATIONS.
var fallbackCollations = map[[2]int16]string{
	{4, 1}:  "UCS_BASIC",
	{4, 2}:  "UNICODE",
	{4, 3}:  "UNICODE_CI",
	{4, 4}:  "UNICODE_CI_AI",
	{21, 1}: "ISO8859_1",
	{21, 16}: "PT_BR",
	{53, 1}: "PXW_INTL",
	{53, 2}: "PXW_INTL850",
	{53, 4}: "PXW_SPAN",
	{53, 6}: "WIN_PTBR",
}

// quoteIdent renders a Firebird identifier as a quoted identifier, preserving
// exact case as read from metadata.
func quoteIdent(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

// typeParams bundles the type-describing fields shared by schema.Column,
// schema.Domain, schema.Parameter and schema.UDFArgument.
type typeParams struct {
	FieldType  int16
	SubType    int16
	Length     int16
	Precision  int16
	Scale      int16
	CharLength int16
	CharSetID  int16
}

// renderType builds the DDL type clause (e.g. "VARCHAR(50) CHARACTER SET
// WIN1252", "NUMERIC(10,2)", "BIGINT", "BLOB SUB_TYPE 1", "CSTRING(80)").
func renderType(t typeParams) string {
	charLen := t.CharLength
	if charLen == 0 {
		charLen = t.Length
	}

	switch t.FieldType {
	case schema.FieldTypeChar:
		return "CHAR(" + itoa(charLen) + ")" + charsetClause(t.CharSetID)
	case schema.FieldTypeVarchar:
		return "VARCHAR(" + itoa(charLen) + ")" + charsetClause(t.CharSetID)
	case schema.FieldTypeCString:
		return "CSTRING(" + itoa(charLen) + ")" + charsetClause(t.CharSetID)
	case schema.FieldTypeSmallint:
		if isExplicitNumeric(t) {
			return fmt.Sprintf("%s(%d,%d)", scaledNumericKeyword(t.SubType), t.Precision, -t.Scale)
		}
		return "SMALLINT"
	case schema.FieldTypeInteger:
		if isExplicitNumeric(t) {
			return fmt.Sprintf("%s(%d,%d)", scaledNumericKeyword(t.SubType), t.Precision, -t.Scale)
		}
		return "INTEGER"
	case schema.FieldTypeInt64:
		if isExplicitNumeric(t) {
			return fmt.Sprintf("%s(%d,%d)", scaledNumericKeyword(t.SubType), t.Precision, -t.Scale)
		}
		return "BIGINT"
	case schema.FieldTypeFloat:
		return "FLOAT"
	case schema.FieldTypeDouble:
		return "DOUBLE PRECISION"
	case schema.FieldTypeDate:
		return "DATE"
	case schema.FieldTypeTime:
		return "TIME"
	case schema.FieldTypeTimestamp:
		return "TIMESTAMP"
	case schema.FieldTypeBlob:
		return fmt.Sprintf("BLOB SUB_TYPE %d", t.SubType)
	default:
		return fmt.Sprintf("/* unsupported RDB$FIELD_TYPE=%d */", t.FieldType)
	}
}

func scaledNumericKeyword(subType int16) string {
	if subType == 2 {
		return "DECIMAL"
	}
	return "NUMERIC"
}

func isExplicitNumeric(t typeParams) bool {
	if t.Scale < 0 {
		return true
	}
	return (t.SubType == 1 || t.SubType == 2) && t.Precision > 0
}

func charsetClause(id int16) string {
	if id == 0 {
		return ""
	}
	name, ok := charsetNames[id]
	if !ok {
		return ""
	}
	return " CHARACTER SET " + name
}

// collationClause renders " COLLATE <name>" when a non-default collation is
// active. Per Firebird 2.5's BNF grammar, COLLATE must be placed AFTER
// DEFAULT, NOT NULL and CHECK clauses on column and domain definitions.
func collationClause(charSetID, collationID int16, collationName string) string {
	if collationName != "" {
		return " COLLATE " + collationName
	}
	if collationID <= 0 {
		return ""
	}
	if name, ok := fallbackCollations[[2]int16{charSetID, collationID}]; ok {
		return " COLLATE " + name
	}
	return ""
}

func columnTypeParams(c *schema.Column) typeParams {
	return typeParams{
		FieldType: c.FieldType, SubType: c.SubType, Length: c.Length,
		Precision: c.Precision, Scale: c.Scale, CharLength: c.CharLength, CharSetID: c.CharSetID,
	}
}

func domainTypeParams(d *schema.Domain) typeParams {
	return typeParams{
		FieldType: d.FieldType, SubType: d.SubType, Length: d.Length,
		Precision: d.Precision, Scale: d.Scale, CharLength: d.CharLength, CharSetID: d.CharSetID,
	}
}

func parameterTypeParams(p *schema.Parameter) typeParams {
	return typeParams{
		FieldType: p.FieldType, SubType: p.SubType, Length: p.Length,
		Precision: p.Precision, Scale: p.Scale, CharLength: p.CharLength, CharSetID: p.CharSetID,
	}
}

func udfArgTypeParams(a *schema.UDFArgument) typeParams {
	return typeParams{
		FieldType: a.FieldType, SubType: a.SubType, Length: a.Length,
		Precision: a.Precision, Scale: a.Scale, CharLength: a.CharLength, CharSetID: a.CharSetID,
	}
}

func itoa(n int16) string {
	return fmt.Sprintf("%d", n)
}
