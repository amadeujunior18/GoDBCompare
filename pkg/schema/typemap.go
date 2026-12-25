package schema

// Firebird RDB$FIELD_TYPE codes, as stored in RDB$FIELDS/RDB$RELATION_FIELDS/RDB$FUNCTION_ARGUMENTS.
// Shared by pkg/diff (safe-widen classification) and pkg/ddl (type rendering).
const (
	FieldTypeSmallint  = 7
	FieldTypeInteger   = 8
	FieldTypeFloat     = 10
	FieldTypeDate      = 12
	FieldTypeTime      = 13
	FieldTypeChar      = 14
	FieldTypeInt64     = 16
	FieldTypeDouble    = 27
	FieldTypeTimestamp = 35
	FieldTypeVarchar   = 37
	FieldTypeCString   = 40
	FieldTypeBlob      = 261
)

// normalizeExactNumericSubType maps RDB$FIELD_SUB_TYPE NULL/0 on a scaled
// integer column to 1 (NUMERIC). Columns restored from very old databases
// can carry a NULL sub_type while behaving exactly like NUMERIC(p,s).
func normalizeExactNumericSubType(fieldType, subType, scale int16) int16 {
	if subType != 0 || scale == 0 {
		return subType
	}
	switch fieldType {
	case FieldTypeSmallint, FieldTypeInteger, FieldTypeInt64:
		return 1
	}
	return subType
}

// normalizeCollationID maps negative/null collation IDs (e.g. -1 found on
// legacy InterBase/Firebird columns with no explicit collation) to 0 (default).
func normalizeCollationID(id int16) int16 {
	if id <= 0 {
		return 0
	}
	return id
}
