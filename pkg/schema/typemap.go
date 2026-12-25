package schema

// Firebird RDB$FIELD_TYPE codes, as stored in RDB$FIELDS/RDB$RELATION_FIELDS.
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
	FieldTypeBlob      = 261
)

// normalizeExactNumericSubType maps RDB$FIELD_SUB_TYPE NULL/0 on a scaled
// integer column to 1 (NUMERIC). Columns restored from very old databases
// can carry a NULL sub_type while behaving exactly like NUMERIC(p,s) —
// found live on a real production master (CONSIGNADOPEDIDOS.CPE_TOTAL:
// INT64, scale -2, sub_type NULL). Left unnormalized, the diff sees a
// difference that no ALTER can ever remove (DSQL always writes sub_type
// 1 or 2), re-emitting the same no-op change on every run.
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
