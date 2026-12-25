package fbclient

/*
#include <ibase.h>
#include <stdlib.h>
#include <string.h>

static XSQLDA* godb_alloc_xsqlda(short n) {
	XSQLDA *xsqlda = (XSQLDA*) malloc(XSQLDA_LENGTH(n));
	memset(xsqlda, 0, XSQLDA_LENGTH(n));
	xsqlda->version = SQLDA_VERSION1;
	xsqlda->sqln = n;
	return xsqlda;
}

static XSQLVAR* godb_xsqlvar(XSQLDA *xsqlda, int i) {
	return &xsqlda->sqlvar[i];
}
*/
import "C"

import "unsafe"

// allocXSQLDA allocates a C-heap XSQLDA sized for n columns (XSQLDA_LENGTH(n)).
// Caller must free it with C.free.
func allocXSQLDA(n int) *C.XSQLDA {
	return C.godb_alloc_xsqlda(C.short(n))
}

func xsqlvarAt(xsqlda *C.XSQLDA, i int) *C.XSQLVAR {
	return C.godb_xsqlvar(xsqlda, C.int(i))
}

// sqlTypeBase strips the "nullable" flag (odd bit) from a Firebird sqltype.
func sqlTypeBase(sqltype C.ISC_SHORT) int {
	return int(sqltype) &^ 1
}

// bufferSizeFor returns the byte size to allocate for sqldata given a
// column's base type and sqllen, per the Firebird wire/type layout.
func bufferSizeFor(base int, sqllen C.ISC_SHORT) int {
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
		return int(sqllen)
	}
}

// prepareOutputBuffers allocates sqldata (and sqlind, always) for every
// XSQLVAR in a described XSQLDA, ready to receive isc_dsql_fetch output.
func prepareOutputBuffers(xsqlda *C.XSQLDA) {
	n := int(xsqlda.sqld)
	for i := 0; i < n; i++ {
		v := xsqlvarAt(xsqlda, i)
		base := sqlTypeBase(v.sqltype)
		size := bufferSizeFor(base, v.sqllen)
		v.sqldata = (*C.ISC_SCHAR)(C.malloc(C.size_t(size)))
		v.sqlind = (*C.ISC_SHORT)(C.malloc(C.size_t(unsafe.Sizeof(C.ISC_SHORT(0)))))
	}
}

func freeOutputBuffers(xsqlda *C.XSQLDA) {
	n := int(xsqlda.sqld)
	for i := 0; i < n; i++ {
		v := xsqlvarAt(xsqlda, i)
		if v.sqldata != nil {
			C.free(unsafe.Pointer(v.sqldata))
			v.sqldata = nil
		}
		if v.sqlind != nil {
			C.free(unsafe.Pointer(v.sqlind))
			v.sqlind = nil
		}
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
