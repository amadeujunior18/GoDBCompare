package fbclient

/*
#include <ibase.h>
#include <string.h>

// godb_status_message drains a chained ISC_STATUS vector via fb_interpret
// entirely on the C side, since fb_interpret's pointer-to-pointer advance
// pattern cannot safely round-trip through a Go-held pointer variable.
static void godb_status_message(const ISC_STATUS *status, char *outbuf, int outbuflen) {
	const ISC_STATUS *vector = status;
	char buf[512];
	outbuf[0] = 0;
	int first = 1;
	while (fb_interpret(buf, sizeof(buf), &vector)) {
		if (!first) {
			strncat(outbuf, ": ", outbuflen - strlen(outbuf) - 1);
		}
		strncat(outbuf, buf, outbuflen - strlen(outbuf) - 1);
		first = 0;
	}
}
*/
import "C"

import (
	"strings"
)

// isc_status_array is a fixed-size ISC_STATUS vector as used by every ISC API call.
type isc_status_array [20]C.ISC_STATUS

func (s *isc_status_array) isError() bool {
	return s[0] == 1 && s[1] != 0
}

// toError decodes an ISC_STATUS vector into a Go error using fb_interpret,
// which can encode multiple chained messages that must be drained in a loop.
func (s *isc_status_array) toError() error {
	if !s.isError() {
		return nil
	}

	var buf [2048]C.char
	C.godb_status_message(&s[0], &buf[0], C.int(len(buf)))
	message := strings.TrimSpace(C.GoString(&buf[0]))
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
