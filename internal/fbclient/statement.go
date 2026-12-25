package fbclient

/*
#include <ibase.h>
#include <stdlib.h>

static ISC_STATUS godb_execute_immediate(ISC_STATUS *status, isc_db_handle *db, isc_tr_handle *trans, unsigned short length, const char *sql) {
	return isc_dsql_execute_immediate(status, db, trans, length, sql, 3, NULL);
}
*/
import "C"

import "unsafe"

// ExecuteDDL runs a single DDL statement with no bound parameters
// (isc_dsql_execute_immediate, SQL dialect 3). This is the only write path
// used by the schema-sync tool: all generated DDL is fully inlined text.
func (t *Tx) ExecuteDDL(sql string) error {
	cSQL := C.CString(sql)
	defer C.free(unsafe.Pointer(cSQL))

	var status isc_status_array
	C.godb_execute_immediate(&status[0], &t.conn.handle, &t.handle, C.ushort(len(sql)), cSQL)
	return status.toError()
}
