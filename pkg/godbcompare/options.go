package godbcompare

import (
	"fmt"
	"log/slog"

	"godbcompare/pkg/apply"
	"godbcompare/pkg/diff"
)

// DropPolicy controls how objects present on target but absent from master
// (orphans) are handled during Compare and Sync.
type DropPolicy = diff.DropPolicy

const (
	// DropPolicyMirrorMaster (the default zero value) mirrors master faithfully,
	// dropping orphaned objects including orphaned tables even when they have rows.
	DropPolicyMirrorMaster = diff.DropPolicyMirrorMaster

	// DropPolicyMirrorSafe drops stateless orphaned objects and drops orphaned
	// tables ONLY when they have zero rows (emitting a Warning otherwise).
	DropPolicyMirrorSafe = diff.DropPolicyMirrorSafe

	// DropPolicyAdditiveOnly never drops orphaned objects or revokes grants;
	// it only creates missing objects and updates existing ones to match master.
	DropPolicyAdditiveOnly = diff.DropPolicyAdditiveOnly
)

// ConnectOptions describes how to attach to one Firebird database.
type ConnectOptions struct {
	Host              string // empty for a local/embedded connection
	Port              int    // default 3050 when Host is set and Port is 0
	Database          string // path to the .fdb/.gdb file (or alias)
	User              string
	Password          string
	Role              string
	Charset           string // connection charset (e.g. "WIN1252"); "" lets Firebird pick its default
	ClientLibraryPath string // optional explicit path to fbclient.dll
}

// dsn builds the classic Firebird connection string: "host/port:path" for a
// TCP connection, or just "path" for a local/embedded one.
func (o ConnectOptions) dsn() string {
	if o.Host == "" {
		return o.Database
	}
	port := o.Port
	if port == 0 {
		port = 3050
	}
	return fmt.Sprintf("%s/%d:%s", o.Host, port, o.Database)
}

// CompareOptions controls how Compare and Sync inspect, filter, report and
// execute schema changes. Its zero value preserves full master mirroring with
// row-count verification enabled.
type CompareOptions struct {
	Logger *slog.Logger // nil disables logging

	// SkipRowCountCheck disables Sync's before/after row-count safety net.
	SkipRowCountCheck bool

	// DropPolicy controls how orphaned objects on target are handled.
	// Defaults to DropPolicyMirrorMaster.
	DropPolicy DropPolicy

	// ObjectFilter, when non-nil, excludes any Change for which it returns false.
	ObjectFilter func(diff.Change) bool

	// LockTimeoutSeconds bounds how long each DDL transaction waits on metadata
	// locks before failing (0 uses the default of 10 seconds).
	LockTimeoutSeconds int

	// OnProgress, when non-nil, is invoked after each Change is attempted in Sync.
	OnProgress func(apply.ProgressEvent)
}

func (o CompareOptions) logger() *slog.Logger {
	if o.Logger != nil {
		return o.Logger
	}
	return slog.New(slog.DiscardHandler)
}

func (o CompareOptions) diffOptions() diff.Options {
	return diff.Options{
		DropPolicy:   o.DropPolicy,
		ObjectFilter: o.ObjectFilter,
	}
}
