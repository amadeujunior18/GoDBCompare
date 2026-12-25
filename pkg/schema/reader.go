package schema

import (
	"fmt"
	"strings"

	"godbcompare/internal/fbclient"
)

// session bundles the connection + transaction used while reading a schema,
// since blob reads (internal/fbclient.Connection.OpenBlobText) need both.
type session struct {
	conn *fbclient.Connection
	tx   *fbclient.Tx
}

// Read builds a full Schema by querying RDB$* system tables over a single
// read transaction.
func Read(conn *fbclient.Connection) (*Schema, error) {
	tx, err := conn.Begin()
	if err != nil {
		return nil, fmt.Errorf("schema: begin read transaction: %w", err)
	}

	s := &session{conn: conn, tx: tx}
	result := &Schema{
		Tables:      map[string]*Table{},
		Domains:     map[string]*Domain{},
		Generators:  map[string]*Generator{},
		Indexes:     map[string]*Index{},
		Constraints: map[string]*Constraint{},
		Triggers:    map[string]*Trigger{},
		Procedures:  map[string]*Procedure{},
		Views:       map[string]*View{},
		Grants:      map[string]*Grant{},
	}

	if err := s.readTables(result); err != nil {
		_ = tx.Rollback()
		return nil, fmt.Errorf("schema: read tables: %w", err)
	}
	if err := s.readDomains(result); err != nil {
		_ = tx.Rollback()
		return nil, fmt.Errorf("schema: read domains: %w", err)
	}
	if err := s.readGenerators(result); err != nil {
		_ = tx.Rollback()
		return nil, fmt.Errorf("schema: read generators: %w", err)
	}
	if err := s.readIndexes(result); err != nil {
		_ = tx.Rollback()
		return nil, fmt.Errorf("schema: read indexes: %w", err)
	}
	if err := s.readConstraints(result); err != nil {
		_ = tx.Rollback()
		return nil, fmt.Errorf("schema: read constraints: %w", err)
	}
	if err := s.readTriggers(result); err != nil {
		_ = tx.Rollback()
		return nil, fmt.Errorf("schema: read triggers: %w", err)
	}
	if err := s.readProcedures(result); err != nil {
		_ = tx.Rollback()
		return nil, fmt.Errorf("schema: read procedures: %w", err)
	}
	if err := s.readViews(result); err != nil {
		_ = tx.Rollback()
		return nil, fmt.Errorf("schema: read views: %w", err)
	}
	if err := s.readGrants(result); err != nil {
		_ = tx.Rollback()
		return nil, fmt.Errorf("schema: read grants: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("schema: commit read transaction: %w", err)
	}
	return result, nil
}

// queryBlob fetches the text content of a blob column, returning "" for a
// null/zero blob id (no allocated blob). The result is trimmed of leading/
// trailing whitespace: source blobs (trigger/procedure/view/default/check)
// only ever gain incidental surrounding whitespace from how the original
// DDL happened to be formatted, and pkg/ddl re-synthesizes its own
// consistent header/spacing around them — comparing untrimmed text would
// make a freshly-applied change look different from master forever
// (breaking idempotency) purely over incidental whitespace.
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

// sqlLiteral escapes a trusted identifier (read back from the database's own
// system tables, never end-user input) for inlining into a query as a string
// literal. There is no bound-parameter path in internal/fbclient by design
// (see plan doc) — this is the documented, deliberately narrow alternative.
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
