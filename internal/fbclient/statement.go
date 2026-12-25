package fbclient

import (
	"fmt"
	"math"
	"runtime"
	"syscall"
	"unsafe"
)

const sqlDialect3 = 3

// ExecuteDDL runs a single DDL/DML statement with no bound parameters
// (isc_dsql_execute_immediate, SQL dialect 3). Firebird 2.5's DSQL wire
// protocol uses a 16-bit unsigned length field; statements exceeding 65535
// bytes are rejected upfront rather than silently truncated via uint16 wrap.
func (t *Tx) ExecuteDDL(sql string) error {
	if len(sql) > math.MaxUint16 {
		return fmt.Errorf("fbclient: SQL statement length (%d bytes) exceeds Firebird 2.5 DSQL 65535-byte limit", len(sql))
	}
	cSQL := cString(sql)

	var status iscStatusArray
	_, _, _ = syscall.SyscallN(
		t.conn.lib.iscDSQLExecuteImmediate.Addr(),
		status.ptr(),
		uintptr(unsafe.Pointer(&t.conn.handle)),
		uintptr(unsafe.Pointer(&t.handle)),
		uintptr(uint16(len(sql))),
		uintptr(unsafe.Pointer(&cSQL[0])),
		sqlDialect3,
		0,
	)
	runtime.KeepAlive(cSQL)
	runtime.KeepAlive(&status)
	runtime.KeepAlive(t)
	return status.toError(t.conn.lib)
}
