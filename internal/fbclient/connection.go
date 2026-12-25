package fbclient

/*
#include <ibase.h>
#include <string.h>
#include <stdlib.h>

static ISC_STATUS godb_attach(ISC_STATUS *status, const char *dbname, isc_db_handle *db, short dpbLen, const char *dpb) {
	return isc_attach_database(status, (short)strlen(dbname), dbname, db, dpbLen, dpb);
}
*/
import "C"

import (
	"unsafe"
)

const (
	iscDPBVersion1    = 1
	iscDPBUserName    = 28
	iscDPBPassword    = 29
	iscDPBLCCtype     = 48
	iscDPBSQLRoleName = 60
)

// Connection is a single attachment to a Firebird database.
type Connection struct {
	handle C.isc_db_handle
}

// Connect attaches to a Firebird database using the classic ISC API
// (isc_attach_database). database is a Firebird connection string,
// e.g. "C:/data/master.fdb" (local) or "localhost/3050:C:/data/master.fdb" (TCP).
func Connect(database, user, password, charset, role string) (*Connection, error) {
	cDatabase := C.CString(database)
	defer C.free(unsafe.Pointer(cDatabase))

	dpb := buildDPB(user, password, charset, role)
	dpbPtr := (*C.char)(unsafe.Pointer(&dpb[0]))

	var status isc_status_array
	var conn Connection

	C.godb_attach(&status[0], cDatabase, &conn.handle, C.short(len(dpb)), dpbPtr)
	if err := status.toError(); err != nil {
		return nil, err
	}
	return &conn, nil
}

// Close detaches from the database (isc_detach_database).
func (c *Connection) Close() error {
	var status isc_status_array
	C.isc_detach_database(&status[0], &c.handle)
	if err := status.toError(); err != nil {
		return err
	}
	return nil
}

func buildDPB(user, password, charset, role string) []byte {
	buf := []byte{iscDPBVersion1}
	buf = appendDPBItem(buf, iscDPBUserName, user)
	buf = appendDPBItem(buf, iscDPBPassword, password)
	if charset != "" {
		buf = appendDPBItem(buf, iscDPBLCCtype, charset)
	}
	if role != "" {
		buf = appendDPBItem(buf, iscDPBSQLRoleName, role)
	}
	return buf
}

func appendDPBItem(buf []byte, tag byte, value string) []byte {
	buf = append(buf, tag, byte(len(value)))
	buf = append(buf, value...)
	return buf
}
