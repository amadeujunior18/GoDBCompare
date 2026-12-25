package fbclient

import (
	"bytes"
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

// iscStatusArray is a fixed-size 20-element ISC_STATUS vector (intptr_t[20]).
type iscStatusArray [20]uintptr

func (s *iscStatusArray) ptr() uintptr {
	return uintptr(unsafe.Pointer(&s[0]))
}

func (s *iscStatusArray) isError() bool {
	return s[0] == 1 && s[1] != 0
}

type interpretState struct {
	status iscStatusArray
	cursor *uintptr
	buf    [512]byte
}

// toError decodes an ISC_STATUS vector into a Go error using fb_interpret,
// draining all chained status messages.
func (s *iscStatusArray) toError(lib *clientDLL) error {
	if !s.isError() {
		return nil
	}

	state := &interpretState{status: *s}
	state.cursor = &state.status[0]

	var parts []string
	for i := 0; i < 32; i++ {
		ret, _, _ := syscall.SyscallN(
			lib.fbInterpret.Addr(),
			uintptr(unsafe.Pointer(&state.buf[0])),
			uintptr(len(state.buf)),
			uintptr(unsafe.Pointer(&state.cursor)),
		)
		if int32(ret) == 0 {
			break
		}
		n := bytes.IndexByte(state.buf[:], 0)
		if n < 0 {
			n = int(ret)
			if n > len(state.buf) {
				n = len(state.buf)
			}
		}
		if part := strings.TrimSpace(string(state.buf[:n])); part != "" {
			parts = append(parts, part)
		}
	}
	runtime.KeepAlive(state)

	message := strings.Join(parts, ": ")
	if message == "" {
		return &FirebirdError{Message: "unknown firebird error"}
	}
	return &FirebirdError{Message: message}
}

// FirebirdError wraps an error reported by the Firebird client library.
type FirebirdError struct {
	Message string
}

func (e *FirebirdError) Error() string {
	return "firebird: " + e.Message
}
