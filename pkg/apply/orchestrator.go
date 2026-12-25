// Package apply executes a diff.Plan against a target Firebird connection.
package apply

import (
	"context"
	"fmt"
	"strings"
	"time"

	"godbcompare/internal/fbclient"
	"godbcompare/pkg/ddl"
	"godbcompare/pkg/diff"
	"godbcompare/pkg/schema"
)

const (
	lockConflictRetries = 5
	lockConflictDelay   = 150 * time.Millisecond
)

// Apply executes plan.Changes against target using default options and an
// uncancelled background context.
func Apply(target *fbclient.Connection, plan *diff.Plan, verifyRowCounts bool) (*Result, error) {
	return ApplyWithContext(context.Background(), target, plan, ApplyOptions{
		VerifyRowCounts: verifyRowCounts,
	})
}

// ApplyWithContext executes plan.Changes against target honoring ctx and opts.
func ApplyWithContext(ctx context.Context, target *fbclient.Connection, plan *diff.Plan, opts ApplyOptions) (*Result, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	result := &Result{Skipped: plan.Warnings}

	var beforeCounts map[string]int64
	if opts.VerifyRowCounts {
		var err error
		beforeCounts, err = countAllTables(ctx, target)
		if err != nil {
			return nil, fmt.Errorf("apply: count rows before: %w", err)
		}
	}

	r := &runner{
		ctx:        ctx,
		target:     target,
		opts:       opts,
		result:     result,
		totalSteps: len(plan.Changes),
	}

	type batchMode int
	const (
		batchNone batchMode = iota
		batchOrphanDrops
		batchCallables
	)

	var currentMode batchMode
	var batch []diff.Change

	flushBatch := func() error {
		if len(batch) == 0 {
			return nil
		}
		allowStubs := currentMode == batchCallables
		items := batch
		batch = nil
		currentMode = batchNone
		return r.applyWithRetry(items, allowStubs)
	}

	modeFor := func(k diff.ChangeKind) batchMode {
		if k == diff.KindViewCreateOrAlter || k == diff.KindProcedureCreateOrAlter {
			return batchCallables
		}
		if k.IsOrphanDrop() {
			return batchOrphanDrops
		}
		return batchNone
	}

	for _, change := range plan.Changes {
		if err := ctx.Err(); err != nil {
			return result, err
		}

		m := modeFor(change.Kind)
		if m != batchNone {
			if currentMode != m {
				if err := flushBatch(); err != nil {
					return result, err
				}
				currentMode = m
			}
			batch = append(batch, change)
			continue
		}

		if err := flushBatch(); err != nil {
			return result, err
		}

		stmts, err := ddl.Generate(change)
		if err != nil {
			r.recordError(change, "", err)
			continue
		}
		if err := r.applyOne(change, stmts); err != nil {
			return result, err
		}
	}
	if err := flushBatch(); err != nil {
		return result, err
	}

	if opts.VerifyRowCounts {
		afterCounts, err := countAllTables(ctx, target)
		if err != nil {
			return result, fmt.Errorf("apply: count rows after: %w", err)
		}
		result.BeforeRowCounts = beforeCounts
		result.AfterRowCounts = afterCounts
		result.RowCountDrops = diffRowCounts(beforeCounts, afterCounts)
	}

	return result, nil
}

type runner struct {
	ctx        context.Context
	target     *fbclient.Connection
	opts       ApplyOptions
	result     *Result
	totalSteps int
	completed  int
}

func (r *runner) notifyProgress(c diff.Change, err error) {
	r.completed++
	if r.opts.OnProgress != nil {
		r.opts.OnProgress(ProgressEvent{
			Index:  r.completed,
			Total:  r.totalSteps,
			Change: c,
			Err:    err,
		})
	}
}

func (r *runner) recordApplied(c diff.Change) {
	r.result.Applied = append(r.result.Applied, c)
	r.notifyProgress(c, nil)
}

func (r *runner) recordError(c diff.Change, sql string, err error) {
	r.result.Errors = append(r.result.Errors, AppliedError{Change: c, SQL: sql, Err: err})
	r.notifyProgress(c, err)
}

func isLockConflict(err error) bool {
	return err != nil && strings.Contains(err.Error(), "lock conflict")
}

func (r *runner) executeDDL(sql string) (ddlErr, fatalErr error) {
	for attempt := 1; attempt <= lockConflictRetries; attempt++ {
		if err := r.ctx.Err(); err != nil {
			return nil, err
		}
		ddlErr, fatalErr = r.executeDDLOnce(sql)
		if !isLockConflict(ddlErr) && !isLockConflict(fatalErr) {
			return ddlErr, fatalErr
		}
		if attempt < lockConflictRetries {
			time.Sleep(lockConflictDelay)
		}
	}
	return ddlErr, fatalErr
}

func (r *runner) executeDDLOnce(sql string) (ddlErr, fatalErr error) {
	tx, err := r.target.BeginDDL(r.opts.LockTimeoutSeconds)
	if err != nil {
		return nil, fmt.Errorf("apply: begin transaction: %w", err)
	}

	if err := tx.ExecuteDDL(sql); err != nil {
		_ = tx.Rollback()
		return err, nil
	}
	if err := tx.Commit(); err != nil {
		_ = tx.Rollback()
		return err, nil
	}
	return nil, nil
}

func (r *runner) applyOne(change diff.Change, stmts []string) error {
	// Defense-in-depth guardrail: never flip RDB$NULL_FLAG=1 directly in the
	// system catalog if the target table currently holds NULL rows in that
	// column, since Firebird does not enforce row checks on system-table
	// UPDATEs and a NULL in a NOT NULL column breaks future gbak restores.
	if change.Kind == diff.KindColumnNullFlagSet {
		hasNulls, err := schema.TableColumnHasNulls(r.target, change.TableName, change.Name)
		if err != nil {
			r.recordError(change, "", fmt.Errorf("apply: check NULL values on %s.%s: %w", change.TableName, change.Name, err))
			return nil
		}
		if hasNulls {
			sql := ""
			if len(stmts) > 0 {
				sql = stmts[0]
			}
			r.recordError(change, sql, fmt.Errorf("cannot set %s.%s to NOT NULL: column contains NULL values", change.TableName, change.Name))
			return nil
		}
	}

	for _, sql := range stmts {
		ddlErr, fatalErr := r.executeDDL(sql)
		if fatalErr != nil {
			return fatalErr
		}
		if ddlErr != nil {
			r.recordError(change, sql, ddlErr)
			return nil
		}
	}
	r.recordApplied(change)
	return nil
}

// applyWithRetry executes a batch of mutually dependent changes across passes
// until all succeed or a pass makes no progress. When allowProcedureStubs is
// true and a pass stalls with pending stored procedures, it makes a one-time
// pass creating empty procedure stubs (registering new parameter signatures)
// to break circular calls and in-use signature transitions.
func (r *runner) applyWithRetry(changes []diff.Change, allowProcedureStubs bool) error {
	type pendingItem struct {
		key       string
		change    diff.Change
		remaining []string
	}

	var pending []pendingItem
	for i, change := range changes {
		stmts, err := ddl.Generate(change)
		if err != nil {
			r.recordError(change, "", err)
			continue
		}
		key := fmt.Sprintf("%d:%s:%s", i, change.Kind, change.Name)
		pending = append(pending, pendingItem{key: key, change: change, remaining: stmts})
	}

	lastErr := make(map[string]error, len(pending))
	lastSQL := make(map[string]string, len(pending))
	stubsAttempted := false

	for len(pending) > 0 {
		if err := r.ctx.Err(); err != nil {
			return err
		}

		var stillPending []pendingItem
		progress := false

		for _, item := range pending {
			for len(item.remaining) > 0 {
				sql := item.remaining[0]
				ddlErr, fatalErr := r.executeDDL(sql)
				if fatalErr != nil {
					return fatalErr
				}
				if ddlErr != nil {
					lastErr[item.key] = ddlErr
					lastSQL[item.key] = sql
					break
				}
				item.remaining = item.remaining[1:]
				progress = true
			}

			if len(item.remaining) > 0 {
				stillPending = append(stillPending, item)
			} else {
				r.recordApplied(item.change)
			}
		}

		if !progress && allowProcedureStubs && !stubsAttempted {
			stubsAttempted = true
			stubProgress := false
			// Pre-register parameter signatures via empty stubs for still-pending
			// procedures so circular calls and signature transitions compile on
			// the next pass, where their full bodies are immediately applied.
			for _, item := range stillPending {
				if item.change.Kind != diff.KindProcedureCreateOrAlter || item.change.Procedure == nil {
					continue
				}
				stubSQL := ddl.ProcedureStubDDL(item.change.Procedure)
				ddlErr, fatalErr := r.executeDDL(stubSQL)
				if fatalErr != nil {
					return fatalErr
				}
				if ddlErr == nil {
					stubProgress = true
				}
			}
			if stubProgress {
				pending = stillPending
				continue
			}
		}

		if !progress {
			for _, item := range stillPending {
				r.recordError(item.change, lastSQL[item.key], lastErr[item.key])
			}
			break
		}
		pending = stillPending
	}
	return nil
}
