package apply

import (
	"context"
	"sort"
	"strings"
	"time"

	"godbcompare/internal/fbclient"
	"godbcompare/pkg/schema"
)

// RowCountDrop records a table whose row count went down between the before
// and after snapshots taken around Apply.
type RowCountDrop struct {
	TableName string
	Before    int64
	After     int64
}

func countAllTables(ctx context.Context, conn *fbclient.Connection) (map[string]int64, error) {
	var lastErr error
	for attempt := 1; attempt <= lockConflictRetries; attempt++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		counts, err := countAllTablesOnce(ctx, conn)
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

func countAllTablesOnce(ctx context.Context, conn *fbclient.Connection) (map[string]int64, error) {
	names, err := schema.ListTableNames(conn)
	if err != nil {
		return nil, err
	}

	tx, err := conn.BeginRead()
	if err != nil {
		return nil, err
	}

	counts := make(map[string]int64, len(names))
	for _, name := range names {
		if err := ctx.Err(); err != nil {
			_ = tx.Rollback()
			return nil, err
		}
		n, err := countRows(tx, name)
		if err != nil {
			_ = tx.Rollback()
			return nil, err
		}
		counts[name] = n
	}

	if err := tx.Commit(); err != nil {
		_ = tx.Rollback()
		return nil, err
	}
	return counts, nil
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

func diffRowCounts(before, after map[string]int64) []RowCountDrop {
	var drops []RowCountDrop
	for name, b := range before {
		a := after[name]
		if a < b {
			drops = append(drops, RowCountDrop{TableName: name, Before: b, After: a})
		}
	}
	sort.Slice(drops, func(i, j int) bool { return drops[i].TableName < drops[j].TableName })
	return drops
}
