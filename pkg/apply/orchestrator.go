// Package apply executes a diff.Plan against a target Firebird connection.
package apply

import (
	"fmt"
	"strings"
	"time"

	"godbcompare/internal/fbclient"
	"godbcompare/pkg/ddl"
	"godbcompare/pkg/diff"
)

// Apply executes plan.Changes against target, in the dependency order they
// already appear in (see pkg/diff.Diff). Each DDL statement runs in its own
// transaction, committed immediately: Firebird's DDL metadata only becomes
// visible to later statements once committed (e.g. a generator must be
// committed before a trigger referencing it can be created), and a failure
// on one statement must never roll back changes already applied earlier in
// the run — see the plan doc's commit-per-statement policy. Most changes
// render to exactly one statement (see pkg/ddl.Generate); a few (e.g.
// replacing an existing view) render to more, executed in order.
//
// View and procedure changes are batched and retried across passes (see
// applyWithRetry): a view can select from another new view or procedure in
// the same plan, and a procedure can call another new procedure — with no
// fixed creation order available for those cases, whatever fails is retried
// as long as each pass makes progress.
//
// When verifyRowCounts is true, Apply takes a row-count snapshot of every
// target table before and after applying the plan, and reports any table
// whose count went down in Result.RowCountDrops — a safety net against
// unexpected data loss, on top of this tool's existing never-DROP-tables
// policy. This costs one SELECT COUNT(*) per table, twice; pass false to
// skip it entirely on large databases where that scan cost isn't wanted.
func Apply(target *fbclient.Connection, plan *diff.Plan, verifyRowCounts bool) (*Result, error) {
	result := &Result{Skipped: plan.Warnings}

	var beforeCounts map[string]int64
	if verifyRowCounts {
		var err error
		beforeCounts, err = countAllTables(target)
		if err != nil {
			return nil, fmt.Errorf("apply: count rows before: %w", err)
		}
	}

	var retryBatch []diff.Change
	flushRetryBatch := func() error {
		if len(retryBatch) == 0 {
			return nil
		}
		err := applyWithRetry(target, retryBatch, result)
		retryBatch = nil
		return err
	}

	for _, change := range plan.Changes {
		// Procedures and views join one shared retry pool: a procedure can
		// call another procedure created in this same plan (Firebird
		// validates EXECUTE PROCEDURE at CREATE time — confirmed live:
		// SP_RECEPCAO_ITEM failed with "Procedure unknown" because its
		// callee happened to come later in the plan), a view can select
		// from another new view, and views/procedures can reference each
		// other — with no fixed order available, retry-until-no-progress
		// converges for all of these.
		if change.Kind == diff.KindViewCreateOrAlter || change.Kind == diff.KindProcedureCreateOrAlter {
			retryBatch = append(retryBatch, change)
			continue
		}
		if err := flushRetryBatch(); err != nil {
			return result, err
		}

		stmts, err := ddl.Generate(change)
		if err != nil {
			result.Errors = append(result.Errors, AppliedError{Change: change, Err: err})
			continue
		}
		if err := applyOne(target, change, stmts, result); err != nil {
			return result, err
		}
	}
	if err := flushRetryBatch(); err != nil {
		return result, err
	}

	if verifyRowCounts {
		afterCounts, err := countAllTables(target)
		if err != nil {
			return result, fmt.Errorf("apply: count rows after: %w", err)
		}
		result.BeforeRowCounts = beforeCounts
		result.AfterRowCounts = afterCounts
		result.RowCountDrops = diffRowCounts(beforeCounts, afterCounts)
	}

	return result, nil
}

// lockConflictRetries/lockConflictDelay bound the retry-on-transient-lock-
// conflict behavior in executeDDL: Firebird's metadata lock manager can
// occasionally report a spurious same-attachment "lock conflict ... Acquire
// lock for relation (RDB$RELATIONS) failed" when DDL statements fire in
// rapid succession — confirmed running this tool against a real production
// database, where it surfaced on different statements across otherwise
// identical runs. It's transient, not a logic error, so a short retry
// clears it; this never masks a genuine, persistent failure since we still
// report the error after exhausting retries.
const (
	lockConflictRetries = 5
	lockConflictDelay   = 150 * time.Millisecond
)

func isLockConflict(err error) bool {
	return err != nil && strings.Contains(err.Error(), "lock conflict")
}

// executeDDL runs sql against target in its own transaction, retrying on a
// transient lock conflict (see above). A non-nil fatalErr means the
// connection itself is unusable (Begin failed) and the caller should abort
// the whole Apply run; a non-nil ddlErr means just this statement failed
// (a schema-level problem) and is safe to record or retry at the change
// level (see applyWithRetry).
func executeDDL(target *fbclient.Connection, sql string) (ddlErr, fatalErr error) {
	for attempt := 1; attempt <= lockConflictRetries; attempt++ {
		ddlErr, fatalErr = executeDDLOnce(target, sql)
		if !isLockConflict(ddlErr) && !isLockConflict(fatalErr) {
			return ddlErr, fatalErr
		}
		if attempt < lockConflictRetries {
			time.Sleep(lockConflictDelay)
		}
	}
	return ddlErr, fatalErr
}

func executeDDLOnce(target *fbclient.Connection, sql string) (ddlErr, fatalErr error) {
	tx, err := target.Begin()
	if err != nil {
		return nil, fmt.Errorf("apply: begin transaction: %w", err)
	}

	if err := tx.ExecuteDDL(sql); err != nil {
		_ = tx.Rollback()
		return err, nil
	}
	// Some DDL failures (e.g. a PRIMARY KEY whose column already contains
	// a null value) only surface at commit time, not at execute time.
	// Found running this tool against a real production database: leaving
	// the transaction un-rolled-back here left the connection unable to
	// acquire any further metadata lock (RDB$RELATIONS) for the rest of
	// the run — every subsequent statement failed with "lock conflict on
	// no wait transaction", even after retries, since nothing was actually
	// transient about it. Rolling back here clears it.
	if err := tx.Commit(); err != nil {
		_ = tx.Rollback()
		return err, nil
	}
	return nil, nil
}

// applyOne executes every statement for change in order, each in its own
// transaction, stopping at the first failure.
func applyOne(target *fbclient.Connection, change diff.Change, stmts []string, result *Result) error {
	for _, sql := range stmts {
		ddlErr, fatalErr := executeDDL(target, sql)
		if fatalErr != nil {
			return fatalErr
		}
		if ddlErr != nil {
			result.Errors = append(result.Errors, AppliedError{Change: change, SQL: sql, Err: ddlErr})
			return nil
		}
	}
	result.Applied = append(result.Applied, change)
	return nil
}

// applyWithRetry applies a batch of view/procedure changes, retrying
// failures across passes: a view can select from another new view (or
// selectable procedure) in the same plan, and a procedure can EXECUTE
// another new procedure — Firebird validates all of these at CREATE time,
// so the referenced object must already exist. There's no fixed dependency
// order available (cross-references aren't modeled), so this just keeps
// retrying whatever hasn't succeeded yet as long as a pass makes progress,
// and gives up — recording permanent errors — once a full pass changes
// nothing.
//
// Progress is tracked per statement, not per change: a view change that
// replaces an existing one renders as [DROP VIEW, CREATE VIEW] (see
// view.go), and if DROP succeeds but CREATE fails (e.g. because it depends
// on another view not yet created), a retry must not re-run DROP — the view
// is already gone. Each pendingView remembers how many of its statements
// already succeeded and only replays the rest.
func applyWithRetry(target *fbclient.Connection, views []diff.Change, result *Result) error {
	type pendingView struct {
		change    diff.Change
		remaining []string
	}

	var pending []pendingView
	for _, change := range views {
		stmts, err := ddl.Generate(change)
		if err != nil {
			result.Errors = append(result.Errors, AppliedError{Change: change, Err: err})
			continue
		}
		pending = append(pending, pendingView{change: change, remaining: stmts})
	}

	lastErr := make(map[string]error, len(pending))
	lastSQL := make(map[string]string, len(pending))

	for len(pending) > 0 {
		var stillPending []pendingView
		progress := false

		for _, pv := range pending {
			for len(pv.remaining) > 0 {
				sql := pv.remaining[0]
				ddlErr, fatalErr := executeDDL(target, sql)
				if fatalErr != nil {
					return fatalErr
				}
				if ddlErr != nil {
					lastErr[pv.change.Name] = ddlErr
					lastSQL[pv.change.Name] = sql
					break
				}
				pv.remaining = pv.remaining[1:]
				progress = true
			}

			if len(pv.remaining) > 0 {
				stillPending = append(stillPending, pv)
			} else {
				result.Applied = append(result.Applied, pv.change)
			}
		}

		if !progress {
			for _, pv := range stillPending {
				result.Errors = append(result.Errors, AppliedError{
					Change: pv.change, SQL: lastSQL[pv.change.Name], Err: lastErr[pv.change.Name],
				})
			}
			break
		}
		pending = stillPending
	}
	return nil
}
