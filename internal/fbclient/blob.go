package fbclient

/*
#include <ibase.h>
*/
import "C"

import "unsafe"

const blobSegmentBufferSize = 4096

// OpenBlobText reads a Firebird text BLOB (trigger/procedure/view source,
// computed/default source, etc.) given its BlobID, concatenating all
// segments into a single string. This is the only blob-reading path this
// tool needs — binary/non-text blobs are out of scope.
func (c *Connection) OpenBlobText(tx *Tx, id BlobID) (string, error) {
	var status isc_status_array
	var blobHandle C.isc_blob_handle

	quad := (*C.ISC_QUAD)(unsafe.Pointer(&id[0]))

	C.isc_open_blob2(&status[0], &c.handle, &tx.handle, &blobHandle, quad, 0, nil)
	if err := status.toError(); err != nil {
		return "", err
	}
	defer func() {
		var closeStatus isc_status_array
		C.isc_close_blob(&closeStatus[0], &blobHandle)
	}()

	buf := make([]byte, blobSegmentBufferSize)
	var actualLength C.ushort
	var out []byte

	for {
		ret := C.isc_get_segment(&status[0], &blobHandle, &actualLength, C.ushort(len(buf)), (*C.ISC_SCHAR)(unsafe.Pointer(&buf[0])))
		if actualLength > 0 {
			out = append(out, buf[:actualLength]...)
		}
		if ret == 0 {
			continue // segment(s) fully read into the buffer; there may be more
		}
		switch status[1] {
		case C.isc_segment:
			continue // buffer was smaller than the segment; keep reading it
		case C.isc_segstr_eof:
			return string(out), nil // end of blob
		default:
			return "", status.toError()
		}
	}
}
