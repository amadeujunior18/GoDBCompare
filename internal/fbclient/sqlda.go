package fbclient

import "unsafe"

const (
	sqldaVersion1 = 1
	dsqlDrop      = 2
)

// xsqlvar mirrors Firebird's C XSQLVAR struct layout on Windows (32/64-bit).
type xsqlvar struct {
	sqltype         int16
	sqlscale        int16
	sqlsubtype      int16
	sqllen          int16
	sqldata         *byte
	sqlind          *int16
	sqlnameLength   int16
	sqlname         [32]byte
	relnameLength   int16
	relname         [32]byte
	ownnameLength   int16
	ownname         [32]byte
	aliasnameLength int16
	aliasname       [32]byte
}

// xsqlda1 mirrors Firebird's C XSQLDA struct with 1 XSQLVAR slot.
type xsqlda1 struct {
	version int16
	sqldaid [8]byte
	sqldabc int32
	sqln    int16
	sqld    int16
	sqlvar  [1]xsqlvar
}

// sqldaArea owns the 8-byte-aligned backing memory for an XSQLDA and all of
// its per-column sqldata/sqlind buffers, keeping them strongly reachable by
// the Go GC for the lifetime of a Rows cursor without manual C heap management.
type sqldaArea struct {
	backing []uint64
	colBufs [][]byte
	colInds []int16
	capCols int
}

func xsqldaLength(n int) uintptr {
	if n < 1 {
		n = 1
	}
	return unsafe.Sizeof(xsqlda1{}) + uintptr(n-1)*unsafe.Sizeof(xsqlvar{})
}

func allocXSQLDA(n int) *sqldaArea {
	if n < 1 {
		n = 1
	}
	words := (xsqldaLength(n) + 7) / 8
	area := &sqldaArea{
		backing: make([]uint64, words),
		capCols: n,
	}
	hdr := area.header()
	hdr.version = sqldaVersion1
	hdr.sqln = int16(n)
	return area
}

func (a *sqldaArea) ptr() uintptr {
	return uintptr(unsafe.Pointer(&a.backing[0]))
}

func (a *sqldaArea) header() *xsqlda1 {
	return (*xsqlda1)(unsafe.Pointer(&a.backing[0]))
}

func (a *sqldaArea) vars() []xsqlvar {
	hdr := a.header()
	return unsafe.Slice(&hdr.sqlvar[0], a.capCols)
}

// sqlTypeBase strips the "nullable" flag (odd bit) from a Firebird sqltype.
func sqlTypeBase(sqltype int16) int {
	return int(sqltype) &^ 1
}

// bufferSizeFor returns the byte size to allocate for sqldata given a
// column's base type and sqllen, per the Firebird wire/type layout.
func bufferSizeFor(base int, sqllen int16) int {
	switch base {
	case sqlText:
		return int(sqllen)
	case sqlVarying:
		return int(sqllen) + 2 // 2-byte length prefix + data
	case sqlShort:
		return 2
	case sqlLong:
		return 4
	case sqlInt64:
		return 8
	case sqlFloat:
		return 4
	case sqlDouble, sqlDFloat:
		return 8
	case sqlTimestamp:
		return 8
	case sqlTypeDate:
		return 4
	case sqlTypeTime:
		return 4
	case sqlBlob, sqlArray:
		return 8 // ISC_QUAD
	default:
		if sqllen > 0 {
			return int(sqllen)
		}
		return 8
	}
}

func (a *sqldaArea) prepareOutputBuffers() {
	n := int(a.header().sqld)
	a.colBufs = make([][]byte, n)
	a.colInds = make([]int16, n)
	vars := a.vars()
	for i := 0; i < n; i++ {
		size := bufferSizeFor(sqlTypeBase(vars[i].sqltype), vars[i].sqllen)
		if size < 1 {
			size = 1
		}
		buf := make([]byte, size)
		a.colBufs[i] = buf
		vars[i].sqldata = &buf[0]
		vars[i].sqlind = &a.colInds[i]
	}
}

// Firebird SQL type codes (base, i.e. with the nullable/odd bit stripped).
const (
	sqlVarying   = 448
	sqlText      = 452
	sqlDouble    = 480
	sqlFloat     = 482
	sqlLong      = 496
	sqlShort     = 500
	sqlTimestamp = 510
	sqlBlob      = 520
	sqlDFloat    = 530
	sqlArray     = 540
	sqlTypeTime  = 560
	sqlTypeDate  = 570
	sqlInt64     = 580
)
