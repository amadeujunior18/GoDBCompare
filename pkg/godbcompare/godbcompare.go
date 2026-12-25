// Package godbcompare is the public Go library facade for comparing and
// synchronizing the structure of two Firebird 2.5 databases (master and
// target). It reads both schemas over non-blocking read-only MVCC snapshots,
// computes a deterministic dependency-ordered Plan according to the configured
// DropPolicy (MirrorMaster by default, MirrorSafe, or AdditiveOnly), formats
// isql-compatible migration scripts (FormatSQL), or applies changes directly
// to target (Sync).
package godbcompare

import (
	"context"
	"fmt"

	"godbcompare/internal/fbclient"
	"godbcompare/pkg/apply"
	"godbcompare/pkg/ddl"
	"godbcompare/pkg/diff"
	"godbcompare/pkg/schema"
)

// Compare reads both schemas over read-only transactions and returns the
// computed Plan without applying anything to target.
func Compare(ctx context.Context, master, target ConnectOptions, opts CompareOptions) (*diff.Plan, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	masterConn, err := connect(master)
	if err != nil {
		return nil, fmt.Errorf("godbcompare: connect to master: %w", err)
	}
	defer masterConn.Close()

	targetConn, err := connect(target)
	if err != nil {
		return nil, fmt.Errorf("godbcompare: connect to target: %w", err)
	}
	defer targetConn.Close()

	return compareConnections(ctx, masterConn, targetConn, master.Database, target.Database, opts)
}

// Sync reads both schemas, computes the Plan, and applies it directly to
// target over a single reused target connection.
func Sync(ctx context.Context, master, target ConnectOptions, opts CompareOptions) (*apply.Result, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	log := opts.logger()

	masterConn, err := connect(master)
	if err != nil {
		return nil, fmt.Errorf("godbcompare: connect to master: %w", err)
	}
	defer masterConn.Close()

	targetConn, err := connect(target)
	if err != nil {
		return nil, fmt.Errorf("godbcompare: connect to target: %w", err)
	}
	defer targetConn.Close()

	plan, err := compareConnections(ctx, masterConn, targetConn, master.Database, target.Database, opts)
	if err != nil {
		return nil, err
	}
	// Release the master connection before potentially long-running target DDL/count scans.
	_ = masterConn.Close()

	result, err := apply.ApplyWithContext(ctx, targetConn, plan, apply.ApplyOptions{
		VerifyRowCounts:    !opts.SkipRowCountCheck,
		LockTimeoutSeconds: opts.LockTimeoutSeconds,
		OnProgress:         opts.OnProgress,
	})
	if err != nil {
		return result, fmt.Errorf("godbcompare: apply plan: %w", err)
	}

	log.InfoContext(ctx, "applied plan", "result", result.Summary())
	return result, nil
}

// FormatSQL renders a diff.Plan as a standalone, isql-compatible Firebird 2.5
// SQL script (including SET TERM blocks for PSQL objects and commented warnings).
func FormatSQL(plan *diff.Plan) (string, error) {
	return ddl.FormatScript(plan)
}

func connect(opts ConnectOptions) (*fbclient.Connection, error) {
	return fbclient.ConnectWithLibrary(
		opts.ClientLibraryPath,
		opts.dsn(),
		opts.User,
		opts.Password,
		opts.Charset,
		opts.Role,
	)
}

func compareConnections(
	ctx context.Context,
	masterConn, targetConn *fbclient.Connection,
	masterLabel, targetLabel string,
	opts CompareOptions,
) (*diff.Plan, error) {
	log := opts.logger()

	log.InfoContext(ctx, "reading master schema", "database", masterLabel)
	masterSchema, err := schema.ReadWithContext(ctx, masterConn, schema.ReadOptions{
		IncludeRowMetadata: false, // master row emptiness is never used
	})
	if err != nil {
		return nil, fmt.Errorf("godbcompare: read master schema: %w", err)
	}

	log.InfoContext(ctx, "reading target schema", "database", targetLabel)
	targetSchema, err := schema.ReadWithContext(ctx, targetConn, schema.ReadOptions{
		IncludeRowMetadata: true,
	})
	if err != nil {
		return nil, fmt.Errorf("godbcompare: read target schema: %w", err)
	}

	if err := inspectNullCandidates(ctx, masterSchema, targetSchema, targetConn); err != nil {
		return nil, fmt.Errorf("godbcompare: inspect nullable target columns: %w", err)
	}

	plan := diff.DiffWithOptions(masterSchema, targetSchema, opts.diffOptions())
	log.InfoContext(ctx, "computed plan", "changes", len(plan.Changes), "warnings", len(plan.Warnings))
	return plan, nil
}

// inspectNullCandidates checks whether existing non-empty target columns that
// master wants flipped from NULL -> NOT NULL currently contain NULL rows, so
// Compare (including dry-run) can warn cleanly instead of scheduling an unsafe
// RDB$NULL_FLAG=1 catalog update or a doomed PRIMARY KEY creation.
func inspectNullCandidates(ctx context.Context, master, target *schema.Schema, targetConn *fbclient.Connection) error {
	for tableName, mt := range master.Tables {
		tt, ok := target.Tables[tableName]
		if !ok || tt.IsEmpty {
			continue
		}
		for _, colName := range mt.ColumnOrder {
			if err := ctx.Err(); err != nil {
				return err
			}
			mc := mt.Columns[colName]
			tc, ok := tt.Columns[colName]
			if !ok || tc.NotNull || !mc.NotNull || mc.ComputedSource != "" || tc.ComputedSource != "" {
				continue
			}
			hasNulls, err := schema.TableColumnHasNulls(targetConn, tableName, colName)
			if err != nil {
				return err
			}
			tc.HasNulls = hasNulls
		}
	}
	return nil
}
