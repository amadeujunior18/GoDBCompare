package fbclient

/*
#include <ibase.h>
#include <stdlib.h>
#include <time.h>

static void godb_decode_timestamp(const ISC_TIMESTAMP *ts, int *y, int *mo, int *d, int *h, int *mi, int *s) {
	struct tm t;
	isc_decode_timestamp((ISC_TIMESTAMP*)ts, &t);
	*y = t.tm_year + 1900; *mo = t.tm_mon + 1; *d = t.tm_mday;
	*h = t.tm_hour; *mi = t.tm_min; *s = t.tm_sec;
}

static void godb_decode_sql_date(const ISC_DATE *d0, int *y, int *mo, int *d) {
	struct tm t;
	isc_decode_sql_date((ISC_DATE*)d0, &t);
	*y = t.tm_year + 1900; *mo = t.tm_mon + 1; *d = t.tm_mday;
}

static void godb_decode_sql_time(const ISC_TIME *tm0, int *h, int *mi, int *s) {
	struct tm t;
	isc_decode_sql_time((ISC_TIME*)tm0, &t);
	*h = t.tm_hour; *mi = t.tm_min; *s = t.tm_sec;
}
*/
import "C"

import (
	"fmt"
	"strings"
	"time"
	"unsafe"
)

// BlobID is an opaque Firebird blob handle (ISC_QUAD) read from a row.
// Pass it to Connection.OpenBlobText to fetch the actual blob content.
type BlobID [8]byte

// Rows iterates the result of a metadata SELECT (internal/fbclient.Query).
// This is a minimal, hand-rolled row iterator scoped to the fixed set of
// RDB$* queries this tool needs — not a database/sql driver.
type Rows struct {
	tx     *Tx
	stmt   C.isc_stmt_handle
	xsqlda *C.XSQLDA
	values []any
	err    error
	closed bool
}

// Query runs a SELECT with no bound parameters and returns an iterator.
func (t *Tx) Query(sql string) (*Rows, error) {
	var status isc_status_array
	var stmt C.isc_stmt_handle

	C.isc_dsql_alloc_statement2(&status[0], &t.conn.handle, &stmt)
	if err := status.toError(); err != nil {
		return nil, err
	}

	cSQL := C.CString(sql)
	defer C.free(unsafe.Pointer(cSQL))

	xsqlda := allocXSQLDA(1)

	C.isc_dsql_prepare(&status[0], &t.handle, &stmt, C.ushort(len(sql)), cSQL, 3, xsqlda)
	if err := status.toError(); err != nil {
		C.free(unsafe.Pointer(xsqlda))
		return nil, err
	}

	if xsqlda.sqld > xsqlda.sqln {
		n := xsqlda.sqld
		C.free(unsafe.Pointer(xsqlda))
		xsqlda = allocXSQLDA(int(n))
		C.isc_dsql_describe(&status[0], &stmt, 1, xsqlda)
		if err := status.toError(); err != nil {
			C.free(unsafe.Pointer(xsqlda))
			return nil, err
		}
	}

	prepareOutputBuffers(xsqlda)

	C.isc_dsql_execute(&status[0], &t.handle, &stmt, 3, nil)
	if err := status.toError(); err != nil {
		freeOutputBuffers(xsqlda)
		C.free(unsafe.Pointer(xsqlda))
		return nil, err
	}

	return &Rows{tx: t, stmt: stmt, xsqlda: xsqlda}, nil
}

// Next advances to the next row (isc_dsql_fetch), returning false at the
// end of the result set or on error (check Err() to distinguish the two).
func (r *Rows) Next() bool {
	if r.closed {
		return false
	}
	var status isc_status_array
	ret := C.isc_dsql_fetch(&status[0], &r.stmt, 3, r.xsqlda)
	if ret == 100 { // no more rows — not an error
		return false
	}
	if err := status.toError(); err != nil {
		r.err = err
		return false
	}
	r.values = decodeRow(r.xsqlda)
	return true
}

// Err returns the error that stopped iteration, if any.
func (r *Rows) Err() error {
	return r.err
}

// Scan copies the current row's decoded values into dest. Supported
// destination types: *any, *string, *int64, *float64, *time.Time, *BlobID.
func (r *Rows) Scan(dest ...any) error {
	if len(dest) != len(r.values) {
		return fmt.Errorf("fbclient: scan expects %d destinations, got %d", len(r.values), len(dest))
	}
	for i, d := range dest {
		if err := assignValue(d, r.values[i]); err != nil {
			return fmt.Errorf("fbclient: scan column %d: %w", i, err)
		}
	}
	return nil
}

// Close drops the statement and releases its output buffers.
func (r *Rows) Close() error {
	if r.closed {
		return nil
	}
	r.closed = true
	freeOutputBuffers(r.xsqlda)
	C.free(unsafe.Pointer(r.xsqlda))

	var status isc_status_array
	C.isc_dsql_free_statement(&status[0], &r.stmt, C.ushort(C.DSQL_drop))
	return status.toError()
}

func decodeRow(xsqlda *C.XSQLDA) []any {
	n := int(xsqlda.sqld)
	values := make([]any, n)
	for i := 0; i < n; i++ {
		v := xsqlvarAt(xsqlda, i)
		if v.sqlind != nil && *v.sqlind == -1 {
			values[i] = nil
			continue
		}
		values[i] = decodeValue(v)
	}
	return values
}

func decodeValue(v *C.XSQLVAR) any {
	switch sqlTypeBase(v.sqltype) {
	case sqlText:
		b := C.GoBytes(unsafe.Pointer(v.sqldata), C.int(v.sqllen))
		return strings.TrimRight(string(b), " ")
	case sqlVarying:
		length := *(*int16)(unsafe.Pointer(v.sqldata))
		data := unsafe.Add(unsafe.Pointer(v.sqldata), 2)
		return string(C.GoBytes(data, C.int(length)))
	case sqlShort:
		raw := int64(*(*int16)(unsafe.Pointer(v.sqldata)))
		return applyScale(raw, int(v.sqlscale))
	case sqlLong:
		raw := int64(*(*int32)(unsafe.Pointer(v.sqldata)))
		return applyScale(raw, int(v.sqlscale))
	case sqlInt64:
		raw := *(*int64)(unsafe.Pointer(v.sqldata))
		return applyScale(raw, int(v.sqlscale))
	case sqlFloat:
		return float64(*(*float32)(unsafe.Pointer(v.sqldata)))
	case sqlDouble, sqlDFloat:
		return *(*float64)(unsafe.Pointer(v.sqldata))
	case sqlTimestamp:
		return decodeTimestamp(v.sqldata)
	case sqlTypeDate:
		return decodeSQLDate(v.sqldata)
	case sqlTypeTime:
		return decodeSQLTime(v.sqldata)
	case sqlBlob, sqlArray:
		var id BlobID
		copy(id[:], C.GoBytes(unsafe.Pointer(v.sqldata), 8))
		return id
	default:
		return nil
	}
}

// applyScale reconstructs a NUMERIC/DECIMAL value stored as a scaled
// integer (sqlscale < 0 means "divide by 10^-scale"); scale 0 stays int64.
func applyScale(raw int64, scale int) any {
	if scale == 0 {
		return raw
	}
	f := float64(raw)
	for i := 0; i < scale; i++ {
		f *= 10
	}
	for i := 0; i > scale; i-- {
		f /= 10
	}
	return f
}

func decodeTimestamp(sqldata *C.ISC_SCHAR) time.Time {
	var y, mo, d, h, mi, s C.int
	C.godb_decode_timestamp((*C.ISC_TIMESTAMP)(unsafe.Pointer(sqldata)), &y, &mo, &d, &h, &mi, &s)
	return time.Date(int(y), time.Month(mo), int(d), int(h), int(mi), int(s), 0, time.UTC)
}

func decodeSQLDate(sqldata *C.ISC_SCHAR) time.Time {
	var y, mo, d C.int
	C.godb_decode_sql_date((*C.ISC_DATE)(unsafe.Pointer(sqldata)), &y, &mo, &d)
	return time.Date(int(y), time.Month(mo), int(d), 0, 0, 0, 0, time.UTC)
}

func decodeSQLTime(sqldata *C.ISC_SCHAR) time.Time {
	var h, mi, s C.int
	C.godb_decode_sql_time((*C.ISC_TIME)(unsafe.Pointer(sqldata)), &h, &mi, &s)
	return time.Date(0, 1, 1, int(h), int(mi), int(s), 0, time.UTC)
}

func assignValue(dest any, value any) error {
	switch d := dest.(type) {
	case *any:
		*d = value
		return nil
	case *string:
		if value == nil {
			*d = ""
			return nil
		}
		s, ok := value.(string)
		if !ok {
			return fmt.Errorf("value is not a string: %T", value)
		}
		*d = s
		return nil
	case *int64:
		if value == nil {
			*d = 0
			return nil
		}
		n, ok := value.(int64)
		if !ok {
			return fmt.Errorf("value is not an int64: %T", value)
		}
		*d = n
		return nil
	case *float64:
		if value == nil {
			*d = 0
			return nil
		}
		switch n := value.(type) {
		case float64:
			*d = n
		case int64:
			*d = float64(n)
		default:
			return fmt.Errorf("value is not numeric: %T", value)
		}
		return nil
	case *time.Time:
		if value == nil {
			*d = time.Time{}
			return nil
		}
		t, ok := value.(time.Time)
		if !ok {
			return fmt.Errorf("value is not a time: %T", value)
		}
		*d = t
		return nil
	case *BlobID:
		if value == nil {
			*d = BlobID{}
			return nil
		}
		b, ok := value.(BlobID)
		if !ok {
			return fmt.Errorf("value is not a blob id: %T", value)
		}
		*d = b
		return nil
	default:
		return fmt.Errorf("unsupported scan destination type %T", dest)
	}
}
