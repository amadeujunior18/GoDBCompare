package fbclient

import (
	"encoding/binary"
	"fmt"
	"math"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

// BlobID is an opaque Firebird blob handle (ISC_QUAD) read from a row.
// Pass it to Connection.OpenBlobText to fetch the actual blob content.
type BlobID [8]byte

// mjdEpochUnix is the Unix timestamp of the Modified Julian Date epoch
// (1858-11-17 00:00:00 UTC) used by Firebird's ISC_DATE representation.
var mjdEpochUnix = time.Date(1858, time.November, 17, 0, 0, 0, 0, time.UTC).Unix()

// Rows iterates the result of a SELECT query (Tx.Query).
type Rows struct {
	tx     *Tx
	stmt   uint32
	area   *sqldaArea
	values []any
	err    error
	closed bool
}

// Query runs a SELECT with no bound parameters and returns an iterator.
func (t *Tx) Query(sql string) (*Rows, error) {
	if len(sql) > math.MaxUint16 {
		return nil, fmt.Errorf("fbclient: SQL query length (%d bytes) exceeds Firebird 2.5 DSQL 65535-byte limit", len(sql))
	}

	lib := t.conn.lib
	var status iscStatusArray
	var stmt uint32

	_, _, _ = syscall.SyscallN(
		lib.iscDSQLAllocStatement2.Addr(),
		status.ptr(),
		uintptr(unsafe.Pointer(&t.conn.handle)),
		uintptr(unsafe.Pointer(&stmt)),
	)
	runtime.KeepAlive(&status)
	runtime.KeepAlive(t)
	if err := status.toError(lib); err != nil {
		return nil, err
	}

	dropStmt := func() {
		var dropStatus iscStatusArray
		_, _, _ = syscall.SyscallN(
			lib.iscDSQLFreeStatement.Addr(),
			dropStatus.ptr(),
			uintptr(unsafe.Pointer(&stmt)),
			dsqlDrop,
		)
		runtime.KeepAlive(&dropStatus)
	}

	cSQL := cString(sql)
	area := allocXSQLDA(1)

	_, _, _ = syscall.SyscallN(
		lib.iscDSQLPrepare.Addr(),
		status.ptr(),
		uintptr(unsafe.Pointer(&t.handle)),
		uintptr(unsafe.Pointer(&stmt)),
		uintptr(uint16(len(sql))),
		uintptr(unsafe.Pointer(&cSQL[0])),
		sqlDialect3,
		area.ptr(),
	)
	runtime.KeepAlive(cSQL)
	runtime.KeepAlive(area)
	runtime.KeepAlive(&status)
	runtime.KeepAlive(t)
	if err := status.toError(lib); err != nil {
		dropStmt()
		return nil, err
	}

	hdr := area.header()
	if hdr.sqld > hdr.sqln {
		area = allocXSQLDA(int(hdr.sqld))
		_, _, _ = syscall.SyscallN(
			lib.iscDSQLDescribe.Addr(),
			status.ptr(),
			uintptr(unsafe.Pointer(&stmt)),
			sqldaVersion1,
			area.ptr(),
		)
		runtime.KeepAlive(area)
		runtime.KeepAlive(&status)
		if err := status.toError(lib); err != nil {
			dropStmt()
			return nil, err
		}
	}

	area.prepareOutputBuffers()

	_, _, _ = syscall.SyscallN(
		lib.iscDSQLExecute.Addr(),
		status.ptr(),
		uintptr(unsafe.Pointer(&t.handle)),
		uintptr(unsafe.Pointer(&stmt)),
		sqldaVersion1,
		0,
	)
	runtime.KeepAlive(area)
	runtime.KeepAlive(&status)
	runtime.KeepAlive(t)
	if err := status.toError(lib); err != nil {
		dropStmt()
		return nil, err
	}

	return &Rows{tx: t, stmt: stmt, area: area}, nil
}

// Next advances to the next row (isc_dsql_fetch), returning false at the
// end of the result set or on error (check Err() to distinguish the two).
func (r *Rows) Next() bool {
	if r.closed {
		return false
	}
	var status iscStatusArray
	ret, _, _ := syscall.SyscallN(
		r.tx.conn.lib.iscDSQLFetch.Addr(),
		status.ptr(),
		uintptr(unsafe.Pointer(&r.stmt)),
		sqldaVersion1,
		r.area.ptr(),
	)
	runtime.KeepAlive(r.area)
	runtime.KeepAlive(&status)
	runtime.KeepAlive(r)
	if int(ret) == 100 {
		return false
	}
	if err := status.toError(r.tx.conn.lib); err != nil {
		r.err = err
		return false
	}
	r.values = decodeRow(r.area)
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
	r.area = nil

	var status iscStatusArray
	_, _, _ = syscall.SyscallN(
		r.tx.conn.lib.iscDSQLFreeStatement.Addr(),
		status.ptr(),
		uintptr(unsafe.Pointer(&r.stmt)),
		dsqlDrop,
	)
	runtime.KeepAlive(&status)
	runtime.KeepAlive(r)
	return status.toError(r.tx.conn.lib)
}

func decodeRow(area *sqldaArea) []any {
	n := int(area.header().sqld)
	vars := area.vars()
	values := make([]any, n)
	for i := 0; i < n; i++ {
		if area.colInds[i] == -1 {
			values[i] = nil
			continue
		}
		values[i] = decodeValue(&vars[i], area.colBufs[i])
	}
	return values
}

func decodeValue(v *xsqlvar, buf []byte) any {
	switch sqlTypeBase(v.sqltype) {
	case sqlText:
		return strings.TrimRight(string(buf[:int(v.sqllen)]), " ")
	case sqlVarying:
		length := int(binary.LittleEndian.Uint16(buf[:2]))
		if length > len(buf)-2 {
			length = len(buf) - 2
		}
		return string(buf[2 : 2+length])
	case sqlShort:
		raw := int64(int16(binary.LittleEndian.Uint16(buf[:2])))
		return applyScale(raw, int(v.sqlscale))
	case sqlLong:
		raw := int64(int32(binary.LittleEndian.Uint32(buf[:4])))
		return applyScale(raw, int(v.sqlscale))
	case sqlInt64:
		raw := int64(binary.LittleEndian.Uint64(buf[:8]))
		return applyScale(raw, int(v.sqlscale))
	case sqlFloat:
		return float64(math.Float32frombits(binary.LittleEndian.Uint32(buf[:4])))
	case sqlDouble, sqlDFloat:
		return math.Float64frombits(binary.LittleEndian.Uint64(buf[:8]))
	case sqlTimestamp:
		days := int32(binary.LittleEndian.Uint32(buf[:4]))
		ticks := binary.LittleEndian.Uint32(buf[4:8])
		return decodeDateTime(days, ticks)
	case sqlTypeDate:
		days := int32(binary.LittleEndian.Uint32(buf[:4]))
		return decodeDateTime(days, 0)
	case sqlTypeTime:
		ticks := binary.LittleEndian.Uint32(buf[:4])
		sec := int(ticks / 10000)
		nsec := int((ticks % 10000) * 100_000)
		return time.Date(0, 1, 1, sec/3600, (sec%3600)/60, sec%60, nsec, time.UTC)
	case sqlBlob, sqlArray:
		var id BlobID
		copy(id[:], buf[:8])
		return id
	default:
		return nil
	}
}

// decodeDateTime converts Firebird's Modified Julian Date (days since
// 1858-11-17) and 100-microsecond ticks into a UTC time.Time in pure Go.
func decodeDateTime(days int32, ticks uint32) time.Time {
	sec := mjdEpochUnix + int64(days)*86400 + int64(ticks/10000)
	nsec := int64(ticks%10000) * 100_000
	return time.Unix(sec, nsec).UTC()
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
