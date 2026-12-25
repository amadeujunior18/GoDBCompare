package apply

import (
	"sort"
	"strings"
	"time"

	"godbcompare/internal/fbclient"
	"godbcompare/pkg/schema"
)

// RowCountDrop records a table whose row count went down between the
// before and after snapshots taken around Apply — a safety-net signal that
// something unexpected happened, since this tool never issues DROP or
// DELETE statements.
type RowCountDrop struct {
	TableName string
	Before    int64
	After     int64
}

// countAllTables returns a row count per user table on conn, via
// SELECT COUNT(*) — a full table scan per table, deliberately: this is only
// used for the opt-in before/after data-loss safety check (see
// Apply's verifyRowCounts parameter), not on any hot path.
//
// Retries the whole pass on a transient lock conflict (see executeDDL's
// comment in orchestrator.go for why that can happen) — cheap enough here
// since this only runs twice per Apply, and simpler than retrying each
// individual query.
func countAllTables(conn *fbclient.Connection) (map[string]int64, error) {
	var lastErr error
	for attempt := 1; attempt <= lockConflictRetries; attempt++ {
		counts, err := countAllTablesOnce(conn)
		if err == nil {
			return counts, nil
		}
		if !isLockConflict(err) {
			return nil, err
		}
		lastErr = err
		if attempt < lockConflictRetries {
			time.Sleep(lockConflictDelay)
		}
	}
	return nil, lastErr
}

func countAllTablesOnce(conn *fbclient.Connection) (map[string]int64, error) {
	names, err := schema.ListTableNames(conn)
	if err != nil {
		return nil, err
	}

	tx, err := conn.Begin()
	if err != nil {
		return nil, err
	}

	counts := make(map[string]int64, len(names))
	for _, name := range names {
		n, err := countRows(tx, name)
		if err != nil {
			_ = tx.Rollback()
			return nil, err
		}
		counts[name] = n
	}

	return counts, tx.Commit()
}

func countRows(tx *fbclient.Tx, tableName string) (int64, error) {
	query := `SELECT COUNT(*) FROM "` + strings.ReplaceAll(tableName, `"`, `""`) + `"`
	rows, err := tx.Query(query)
	if err != nil {
		return 0, err
	}
	defer rows.Close()

	var n int64
	if rows.Next() {
		if err := rows.Scan(&n); err != nil {
			return 0, err
		}
	}
	return n, rows.Err()
}

// diffRowCounts compares a before/after row-count snapshot and returns only
// the tables whose count went down. A table missing from after (which
// should never happen, since this tool never drops tables) counts as having
// dropped to zero. A table present only in after (newly created during this
// run) is not a drop and is ignored.
func diffRowCounts(before, after map[string]int64) []RowCountDrop {
	var drops []RowCountDrop
	for name, b := range before {
		a := after[name] // 0 if missing entirely
		if a < b {
			drops = append(drops, RowCountDrop{TableName: name, Before: b, After: a})
		}
	}
	sort.Slice(drops, func(i, j int) bool { return drops[i].TableName < drops[j].TableName })
	return drops
}
