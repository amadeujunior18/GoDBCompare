package fbclient

import (
	"fmt"
	"math"
	"runtime"
	"syscall"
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
// On Windows (both 32-bit and 64-bit), FB_API_HANDLE is a 32-bit value.
type Connection struct {
	lib    *clientDLL
	handle uint32
}

// Connect attaches to a Firebird database using the default fbclient.dll discovery.
func Connect(database, user, password, charset, role string) (*Connection, error) {
	return ConnectWithLibrary("", database, user, password, charset, role)
}

// ConnectWithLibrary attaches to a Firebird database using an optional explicit
// path to fbclient.dll (when libraryPath is empty, standard locations are searched).
func ConnectWithLibrary(libraryPath, database, user, password, charset, role string) (*Connection, error) {
	if len(database) > math.MaxInt16 {
		return nil, fmt.Errorf("fbclient: database path exceeds %d bytes", math.MaxInt16)
	}
	dpb, err := buildDPB(user, password, charset, role)
	if err != nil {
		return nil, err
	}

	lib, err := loadClientDLL(libraryPath)
	if err != nil {
		return nil, err
	}

	cDatabase := cString(database)
	var status iscStatusArray
	conn := &Connection{lib: lib}

	_, _, _ = syscall.SyscallN(
		lib.iscAttachDatabase.Addr(),
		status.ptr(),
		uintptr(uint16(len(database))),
		uintptr(unsafe.Pointer(&cDatabase[0])),
		uintptr(unsafe.Pointer(&conn.handle)),
		uintptr(uint16(len(dpb))),
		uintptr(unsafe.Pointer(&dpb[0])),
	)
	runtime.KeepAlive(cDatabase)
	runtime.KeepAlive(dpb)
	runtime.KeepAlive(&status)
	runtime.KeepAlive(conn)

	if err := status.toError(lib); err != nil {
		return nil, err
	}
	return conn, nil
}

// Close detaches from the database (isc_detach_database).
func (c *Connection) Close() error {
	if c == nil || c.handle == 0 {
		return nil
	}
	var status iscStatusArray
	_, _, _ = syscall.SyscallN(
		c.lib.iscDetachDatabase.Addr(),
		status.ptr(),
		uintptr(unsafe.Pointer(&c.handle)),
	)
	runtime.KeepAlive(&status)
	runtime.KeepAlive(c)
	return status.toError(c.lib)
}

func buildDPB(user, password, charset, role string) ([]byte, error) {
	buf := []byte{iscDPBVersion1}
	var err error
	if buf, err = appendDPBItem(buf, "user", iscDPBUserName, user); err != nil {
		return nil, err
	}
	if buf, err = appendDPBItem(buf, "password", iscDPBPassword, password); err != nil {
		return nil, err
	}
	if charset != "" {
		if buf, err = appendDPBItem(buf, "charset", iscDPBLCCtype, charset); err != nil {
			return nil, err
		}
	}
	if role != "" {
		if buf, err = appendDPBItem(buf, "role", iscDPBSQLRoleName, role); err != nil {
			return nil, err
		}
	}
	return buf, nil
}

func appendDPBItem(buf []byte, label string, tag byte, value string) ([]byte, error) {
	if len(value) > math.MaxUint8 {
		return nil, fmt.Errorf("fbclient: %s exceeds maximum DPB item length of 255 bytes", label)
	}
	buf = append(buf, tag, byte(len(value)))
	buf = append(buf, value...)
	return buf, nil
}
