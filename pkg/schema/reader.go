package schema

import (
	"context"
	"fmt"
	"strings"

	"godbcompare/internal/fbclient"
)

// ReadOptions customizes how ReadWithContext inspects a database.
type ReadOptions struct {
	// IncludeRowMetadata enables per-table "SELECT 1 FROM t ROWS 1" checks
	// to populate Table.IsEmpty. Needed only on target databases (master's
	// emptiness is never consulted by pkg/diff).
	IncludeRowMetadata bool
}

// session bundles the connection, read-only transaction and cancellation
// context used while reading a schema.
type session struct {
	ctx  context.Context
	conn *fbclient.Connection
	tx   *fbclient.Tx
	opts ReadOptions
}

func (s *session) checkCtx() error {
	if s.ctx == nil {
		return nil
	}
	return s.ctx.Err()
}

// Read builds a full Schema (including Table.IsEmpty) over a single read-only
// MVCC snapshot transaction.
func Read(conn *fbclient.Connection) (*Schema, error) {
	return ReadWithContext(context.Background(), conn, ReadOptions{IncludeRowMetadata: true})
}

// ReadWithContext builds a Schema honoring ctx cancellation and ReadOptions.
func ReadWithContext(ctx context.Context, conn *fbclient.Connection, opts ReadOptions) (*Schema, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	tx, err := conn.BeginRead()
	if err != nil {
		return nil, fmt.Errorf("schema: begin read transaction: %w", err)
	}

	s := &session{ctx: ctx, conn: conn, tx: tx, opts: opts}
	result := NewSchema()

	steps := []struct {
		label string
		fn    func(*Schema) error
	}{
		{"tables", s.readTables},
		{"columns", s.readAllColumns},
		{"domains", s.readDomains},
		{"generators", s.readGenerators},
		{"indexes and constraints", s.readIndexesAndConstraints},
		{"triggers", s.readTriggers},
		{"procedures", s.readProcedures},
		{"views", s.readViews},
		{"udfs", s.readUDFs},
		{"exceptions", s.readExceptions},
		{"roles", s.readRoles},
		{"grants", s.readGrants},
	}

	for _, step := range steps {
		if err := s.checkCtx(); err != nil {
			_ = tx.Rollback()
			return nil, err
		}
		if err := step.fn(result); err != nil {
			_ = tx.Rollback()
			return nil, fmt.Errorf("schema: read %s: %w", step.label, err)
		}
	}

	if err := tx.Commit(); err != nil {
		_ = tx.Rollback()
		return nil, fmt.Errorf("schema: commit read transaction: %w", err)
	}
	return result, nil
}

// queryBlob fetches and trims the text content of a blob column, returning ""
// for a null/zero blob id (no allocated blob).
func (s *session) queryBlob(id fbclient.BlobID) (string, error) {
	if id == (fbclient.BlobID{}) {
		return "", nil
	}
	text, err := s.conn.OpenBlobText(s.tx, id)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(text), nil
}

func sqlLiteral(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

func asString(v any) string {
	if v == nil {
		return ""
	}
	s, _ := v.(string)
	return s
}

func asInt16(v any) int16 {
	if v == nil {
		return 0
	}
	n, _ := v.(int64)
	return int16(n)
}

func asBool(v any) bool {
	if v == nil {
		return false
	}
	n, _ := v.(int64)
	return n != 0
}

func asBlobID(v any) fbclient.BlobID {
	if v == nil {
		return fbclient.BlobID{}
	}
	id, _ := v.(fbclient.BlobID)
	return id
}
