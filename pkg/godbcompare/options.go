package godbcompare

import (
	"fmt"
	"log/slog"
)

// ConnectOptions describes how to attach to one Firebird database.
type ConnectOptions struct {
	Host     string // empty for a local/embedded connection
	Port     int    // default 3050 when Host is set and Port is 0
	Database string // path to the .fdb file (or alias)
	User     string
	Password string
	Role     string
	Charset  string // connection charset (e.g. "WIN1252"); "" lets Firebird pick its default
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

// CompareOptions controls how Compare/Sync report progress and behave.
type CompareOptions struct {
	Logger *slog.Logger // nil disables logging

	// SkipRowCountCheck disables Sync's before/after row-count safety net
	// (see pkg/apply.Apply). It costs one SELECT COUNT(*) per target table,
	// twice; set this when that scan cost isn't wanted (e.g. very large
	// databases run repeatedly) or the check isn't needed. Compare (the
	// read-only, no-apply path) is never affected either way.
	SkipRowCountCheck bool
}

func (o CompareOptions) logger() *slog.Logger {
	if o.Logger != nil {
		return o.Logger
	}
	return slog.New(slog.DiscardHandler)
}
