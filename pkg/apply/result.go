package apply

import (
	"fmt"

	"godbcompare/pkg/diff"
)

// AppliedError pairs a Change that failed to apply with the SQL that was
// attempted and the error Firebird returned.
type AppliedError struct {
	Change diff.Change
	SQL    string
	Err    error
}

func (e *AppliedError) Error() string {
	return e.Err.Error()
}

// Result is the outcome of applying a diff.Plan to the target database.
// A partial result (some Applied, some Errors) is expected and normal —
// one failing statement never aborts the rest of the run (see orchestrator.go).
type Result struct {
	Applied []diff.Change
	Skipped []diff.Warning // carried over verbatim from diff.Plan.Warnings
	Errors  []AppliedError

	// Row-count safety check (see Apply's verifyRowCounts parameter): a
	// before/after snapshot of every target table's row count, taken around
	// the whole apply run. RowCountDrops lists any table whose count went
	// down — this tool never issues DROP/DELETE, so a non-empty result here
	// signals something unexpected happened and deserves investigation.
	// All three are nil when the check was skipped.
	BeforeRowCounts map[string]int64
	AfterRowCounts  map[string]int64
	RowCountDrops   []RowCountDrop
}

func (r *Result) Summary() string {
	s := fmt.Sprintf("applied=%d skipped=%d errors=%d", len(r.Applied), len(r.Skipped), len(r.Errors))
	if len(r.RowCountDrops) > 0 {
		s += fmt.Sprintf(" DATA_LOSS_DETECTED=%d table(s)", len(r.RowCountDrops))
	}
	return s
}
