//go:build windows

package fbclient

/*
#cgo CFLAGS: -I"C:/Program Files/Firebird/Firebird_2_5/include"
#cgo LDFLAGS: -L${SRCDIR}/lib/windows_amd64 -lfbclient
*/
import "C"
