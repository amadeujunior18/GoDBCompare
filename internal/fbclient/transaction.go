package fbclient

/*
#include <ibase.h>

static ISC_STATUS godb_start_transaction(ISC_STATUS *status, isc_tr_handle *trans, isc_db_handle *db, short tpbLen, const char *tpb) {
	return isc_start_transaction(status, trans, 1, db, tpbLen, tpb);
}
*/
import "C"

import "unsafe"

// Default TPB: read/write, consistency (table-level locking), wait on lock
// conflicts. Used for both metadata reads and DDL execution — this tool never
// runs concurrent writers against the same database, so a single TPB profile
// is enough (see plan doc, section on transaction/commit considerations).
var defaultTPB = []byte{C.isc_tpb_version3, C.isc_tpb_write, C.isc_tpb_consistency, C.isc_tpb_wait}

// Tx is a single Firebird transaction (isc_tr_handle).
type Tx struct {
	conn   *Connection
	handle C.isc_tr_handle
}

// Begin starts a new transaction against the connection (isc_start_transaction).
func (c *Connection) Begin() (*Tx, error) {
	var status isc_status_array
	tx := &Tx{conn: c}

	tpbPtr := (*C.char)(nil)
	if len(defaultTPB) > 0 {
		tpbPtr = (*C.char)(unsafe.Pointer(&defaultTPB[0]))
	}

	C.godb_start_transaction(&status[0], &tx.handle, &c.handle, C.short(len(defaultTPB)), tpbPtr)
	if err := status.toError(); err != nil {
		return nil, err
	}
	return tx, nil
}

// Commit commits the transaction (isc_commit_transaction).
func (t *Tx) Commit() error {
	var status isc_status_array
	C.isc_commit_transaction(&status[0], &t.handle)
	return status.toError()
}

// Rollback rolls back the transaction (isc_rollback_transaction).
func (t *Tx) Rollback() error {
	var status isc_status_array
	C.isc_rollback_transaction(&status[0], &t.handle)
	return status.toError()
}
