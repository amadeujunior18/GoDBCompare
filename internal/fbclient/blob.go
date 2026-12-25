package fbclient

import (
	"runtime"
	"syscall"
	"unsafe"
)

const (
	blobSegmentBufferSize = 4096
	iscSegment            = 335544366
	iscSegstrEOF          = 335544367
)

// OpenBlobText reads a Firebird text BLOB (trigger/procedure/view source,
// computed/default source, description, etc.) given its BlobID, concatenating
// all segments into a single string.
func (c *Connection) OpenBlobText(tx *Tx, id BlobID) (string, error) {
	lib := c.lib
	var status iscStatusArray
	var blobHandle uint32
	quad := id

	_, _, _ = syscall.SyscallN(
		lib.iscOpenBlob2.Addr(),
		status.ptr(),
		uintptr(unsafe.Pointer(&c.handle)),
		uintptr(unsafe.Pointer(&tx.handle)),
		uintptr(unsafe.Pointer(&blobHandle)),
		uintptr(unsafe.Pointer(&quad[0])),
		0,
		0,
	)
	runtime.KeepAlive(&quad)
	runtime.KeepAlive(&status)
	runtime.KeepAlive(c)
	runtime.KeepAlive(tx)
	if err := status.toError(lib); err != nil {
		return "", err
	}
	defer func() {
		var closeStatus iscStatusArray
		_, _, _ = syscall.SyscallN(
			lib.iscCloseBlob.Addr(),
			closeStatus.ptr(),
			uintptr(unsafe.Pointer(&blobHandle)),
		)
		runtime.KeepAlive(&closeStatus)
	}()

	buf := make([]byte, blobSegmentBufferSize)
	var actualLength uint16
	var out []byte

	for {
		ret, _, _ := syscall.SyscallN(
			lib.iscGetSegment.Addr(),
			status.ptr(),
			uintptr(unsafe.Pointer(&blobHandle)),
			uintptr(unsafe.Pointer(&actualLength)),
			uintptr(len(buf)),
			uintptr(unsafe.Pointer(&buf[0])),
		)
		runtime.KeepAlive(buf)
		runtime.KeepAlive(&status)
		if actualLength > 0 {
			out = append(out, buf[:actualLength]...)
		}
		if ret == 0 {
			continue
		}
		switch status[1] {
		case iscSegment:
			continue
		case iscSegstrEOF:
			return string(out), nil
		default:
			return "", status.toError(lib)
		}
	}
}
