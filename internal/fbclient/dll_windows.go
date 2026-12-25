//go:build windows

package fbclient

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"syscall"
)

// cString returns a null-terminated byte slice copy of s for passing &b[0]
// across a synchronous DLL call (keep the slice alive with runtime.KeepAlive).
func cString(s string) []byte {
	b := make([]byte, len(s)+1)
	copy(b, s)
	return b
}

// clientDLL holds resolved procedure handles for a loaded fbclient.dll.
type clientDLL struct {
	dll                     *syscall.LazyDLL
	iscAttachDatabase       *syscall.LazyProc
	iscDetachDatabase       *syscall.LazyProc
	iscStartMultiple        *syscall.LazyProc
	iscCommitTransaction    *syscall.LazyProc
	iscRollbackTransaction  *syscall.LazyProc
	iscDSQLExecuteImmediate *syscall.LazyProc
	iscDSQLAllocStatement2  *syscall.LazyProc
	iscDSQLPrepare          *syscall.LazyProc
	iscDSQLDescribe         *syscall.LazyProc
	iscDSQLExecute          *syscall.LazyProc
	iscDSQLFetch            *syscall.LazyProc
	iscDSQLFreeStatement    *syscall.LazyProc
	iscOpenBlob2            *syscall.LazyProc
	iscGetSegment           *syscall.LazyProc
	iscCloseBlob            *syscall.LazyProc
	fbInterpret             *syscall.LazyProc
}

var (
	dllCacheMu sync.Mutex
	dllCache   = map[string]*clientDLL{}
)

// defaultLibraryCandidates lists standard Firebird 2.5 client locations on
// Windows, tried in order when fbclient.dll is not found on PATH.
func defaultLibraryCandidates() []string {
	candidates := []string{"fbclient.dll"}
	for _, env := range []string{"ProgramFiles", "ProgramFiles(x86)"} {
		if base := os.Getenv(env); base != "" {
			candidates = append(candidates,
				filepath.Join(base, "Firebird", "Firebird_2_5", "bin", "fbclient.dll"),
				filepath.Join(base, "Firebird", "Firebird_2_5", "WOW64", "fbclient.dll"),
				filepath.Join(base, "Firebird", "Firebird_2_5", "fbclient.dll"),
			)
		}
	}
	candidates = append(candidates,
		`C:\Program Files\Firebird\Firebird_2_5\bin\fbclient.dll`,
		`C:\Program Files\Firebird\Firebird_2_5\WOW64\fbclient.dll`,
	)
	return candidates
}

func loadClientDLL(customPath string) (*clientDLL, error) {
	dllCacheMu.Lock()
	defer dllCacheMu.Unlock()

	if cached, ok := dllCache[customPath]; ok {
		return cached, nil
	}

	var candidates []string
	if customPath != "" {
		candidates = []string{customPath}
	} else {
		candidates = defaultLibraryCandidates()
	}

	var loaded *syscall.LazyDLL
	var lastErr error
	for _, path := range candidates {
		d := syscall.NewLazyDLL(path)
		if err := d.Load(); err != nil {
			lastErr = err
			continue
		}
		loaded = d
		break
	}
	if loaded == nil {
		return nil, fmt.Errorf("fbclient: unable to load fbclient.dll: %w", lastErr)
	}

	c := &clientDLL{
		dll:                     loaded,
		iscAttachDatabase:       loaded.NewProc("isc_attach_database"),
		iscDetachDatabase:       loaded.NewProc("isc_detach_database"),
		iscStartMultiple:        loaded.NewProc("isc_start_multiple"),
		iscCommitTransaction:    loaded.NewProc("isc_commit_transaction"),
		iscRollbackTransaction:  loaded.NewProc("isc_rollback_transaction"),
		iscDSQLExecuteImmediate: loaded.NewProc("isc_dsql_execute_immediate"),
		iscDSQLAllocStatement2:  loaded.NewProc("isc_dsql_alloc_statement2"),
		iscDSQLPrepare:          loaded.NewProc("isc_dsql_prepare"),
		iscDSQLDescribe:         loaded.NewProc("isc_dsql_describe"),
		iscDSQLExecute:          loaded.NewProc("isc_dsql_execute"),
		iscDSQLFetch:            loaded.NewProc("isc_dsql_fetch"),
		iscDSQLFreeStatement:    loaded.NewProc("isc_dsql_free_statement"),
		iscOpenBlob2:            loaded.NewProc("isc_open_blob2"),
		iscGetSegment:           loaded.NewProc("isc_get_segment"),
		iscCloseBlob:            loaded.NewProc("isc_close_blob"),
		fbInterpret:             loaded.NewProc("fb_interpret"),
	}

	for _, p := range []*syscall.LazyProc{
		c.iscAttachDatabase, c.iscDetachDatabase, c.iscStartMultiple,
		c.iscCommitTransaction, c.iscRollbackTransaction, c.iscDSQLExecuteImmediate,
		c.iscDSQLAllocStatement2, c.iscDSQLPrepare, c.iscDSQLDescribe,
		c.iscDSQLExecute, c.iscDSQLFetch, c.iscDSQLFreeStatement,
		c.iscOpenBlob2, c.iscGetSegment, c.iscCloseBlob, c.fbInterpret,
	} {
		if err := p.Find(); err != nil {
			return nil, fmt.Errorf("fbclient: missing symbol in %s: %w", loaded.Name, err)
		}
	}

	dllCache[customPath] = c
	return c, nil
}
