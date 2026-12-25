package fbclient

import (
	"runtime"
	"syscall"
	"unsafe"
)

const (
	iscTPBVersion3     = 3
	iscTPBConcurrency  = 2
	iscTPBWait         = 6
	iscTPBRead         = 8
	iscTPBWrite        = 9
	iscTPBLockTimeout  = 21
	defaultLockTimeout = 10 // seconds
)

// readTPB starts a read-only MVCC snapshot transaction: it sees a consistent
// database snapshot without taking table-level locks or blocking active ERP
// writers on production databases.
var readTPB = []byte{iscTPBVersion3, iscTPBRead, iscTPBConcurrency, iscTPBWait}

// buildDDLTPB constructs a read-write concurrency transaction parameter block
// with a bounded lock timeout (in seconds) so DDL statements do not hang
// forever if an external session holds an uncommitted lock.
func buildDDLTPB(lockTimeoutSec int) []byte {
	if lockTimeoutSec <= 0 {
		lockTimeoutSec = defaultLockTimeout
	}
	t := uint32(lockTimeoutSec)
	return []byte{
		iscTPBVersion3,
		iscTPBWrite,
		iscTPBConcurrency,
		iscTPBWait,
		iscTPBLockTimeout, 4,
		byte(t), byte(t >> 8), byte(t >> 16), byte(t >> 24),
	}
}

// iscTEB matches Firebird's ISC_TEB transaction existence block on Windows
// (LLP64: C 'long' is always 32-bit, padded by Go before tpbPtr on amd64).
type iscTEB struct {
	dbPtr  *uint32
	tpbLen int32
	tpbPtr *byte
}

// Tx is a single Firebird transaction (isc_tr_handle).
type Tx struct {
	conn   *Connection
	handle uint32
}

// Begin starts a read/write DDL transaction with the default lock timeout.
func (c *Connection) Begin() (*Tx, error) {
	return c.BeginDDL(defaultLockTimeout)
}

// BeginDDL starts a read/write transaction with the specified lock timeout in seconds.
func (c *Connection) BeginDDL(lockTimeoutSec int) (*Tx, error) {
	return c.beginWithTPB(buildDDLTPB(lockTimeoutSec))
}

// BeginRead starts a read-only MVCC snapshot transaction for catalog and row-count queries.
func (c *Connection) BeginRead() (*Tx, error) {
	return c.beginWithTPB(readTPB)
}

func (c *Connection) beginWithTPB(tpb []byte) (*Tx, error) {
	tpbCopy := append([]byte(nil), tpb...)
	teb := &iscTEB{
		dbPtr:  &c.handle,
		tpbLen: int32(len(tpbCopy)),
		tpbPtr: &tpbCopy[0],
	}

	var status iscStatusArray
	tx := &Tx{conn: c}

	_, _, _ = syscall.SyscallN(
		c.lib.iscStartMultiple.Addr(),
		status.ptr(),
		uintptr(unsafe.Pointer(&tx.handle)),
		1,
		uintptr(unsafe.Pointer(teb)),
	)
	runtime.KeepAlive(c)
	runtime.KeepAlive(tpbCopy)
	runtime.KeepAlive(teb)
	runtime.KeepAlive(&status)
	runtime.KeepAlive(tx)

	if err := status.toError(c.lib); err != nil {
		return nil, err
	}
	return tx, nil
}

// Commit commits the transaction (isc_commit_transaction).
func (t *Tx) Commit() error {
	var status iscStatusArray
	_, _, _ = syscall.SyscallN(
		t.conn.lib.iscCommitTransaction.Addr(),
		status.ptr(),
		uintptr(unsafe.Pointer(&t.handle)),
	)
	runtime.KeepAlive(&status)
	runtime.KeepAlive(t)
	return status.toError(t.conn.lib)
}

// Rollback rolls back the transaction (isc_rollback_transaction).
func (t *Tx) Rollback() error {
	if t == nil || t.handle == 0 {
		return nil
	}
	var status iscStatusArray
	_, _, _ = syscall.SyscallN(
		t.conn.lib.iscRollbackTransaction.Addr(),
		status.ptr(),
		uintptr(unsafe.Pointer(&t.handle)),
	)
	runtime.KeepAlive(&status)
	runtime.KeepAlive(t)
	return status.toError(t.conn.lib)
}
