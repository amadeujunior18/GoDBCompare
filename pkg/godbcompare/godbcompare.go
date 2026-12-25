// Package godbcompare is the public entry point for comparing and
// synchronizing the structure of two Firebird 2.5 databases: it reads the
// schema of a "master" and a "target" database, computes the additive
// changes needed to bring target up to date with master, and (via Sync)
// applies them directly. It never drops or alters anything on target — see
// pkg/diff for the exact policy.
package godbcompare

import (
	"context"
	"fmt"

	"godbcompare/internal/fbclient"
	"godbcompare/pkg/apply"
	"godbcompare/pkg/diff"
	"godbcompare/pkg/schema"
)

// Compare reads both schemas and returns the additive Plan without applying
// anything to target.
func Compare(ctx context.Context, master, target ConnectOptions, opts CompareOptions) (*diff.Plan, error) {
	log := opts.logger()

	log.InfoContext(ctx, "reading master schema", "database", master.Database)
	masterSchema, err := readSchema(master)
	if err != nil {
		return nil, fmt.Errorf("godbcompare: read master schema: %w", err)
	}

	log.InfoContext(ctx, "reading target schema", "database", target.Database)
	targetSchema, err := readSchema(target)
	if err != nil {
		return nil, fmt.Errorf("godbcompare: read target schema: %w", err)
	}

	plan := diff.Diff(masterSchema, targetSchema)
	log.InfoContext(ctx, "computed plan", "changes", len(plan.Changes), "warnings", len(plan.Warnings))
	return plan, nil
}

// Sync reads both schemas, computes the Plan, and applies it directly to
// target — this tool always applies; there is no separate dry-run mode.
func Sync(ctx context.Context, master, target ConnectOptions, opts CompareOptions) (*apply.Result, error) {
	log := opts.logger()

	plan, err := Compare(ctx, master, target, opts)
	if err != nil {
		return nil, err
	}

	targetConn, err := fbclient.Connect(target.dsn(), target.User, target.Password, target.Charset, target.Role)
	if err != nil {
		return nil, fmt.Errorf("godbcompare: connect to target: %w", err)
	}
	defer targetConn.Close()

	result, err := apply.Apply(targetConn, plan, !opts.SkipRowCountCheck)
	if err != nil {
		return result, fmt.Errorf("godbcompare: apply plan: %w", err)
	}

	log.InfoContext(ctx, "applied plan", "result", result.Summary())
	return result, nil
}

func readSchema(opts ConnectOptions) (*schema.Schema, error) {
	conn, err := fbclient.Connect(opts.dsn(), opts.User, opts.Password, opts.Charset, opts.Role)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	return schema.Read(conn)
}
