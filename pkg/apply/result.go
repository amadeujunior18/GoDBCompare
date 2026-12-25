package apply

import (
	"fmt"

	"godbcompare/pkg/diff"
)

// ProgressEvent is emitted to ApplyOptions.OnProgress after each Change is
// attempted during plan execution.
type ProgressEvent struct {
	Index  int         // 1-based step index
	Total  int         // total changes in plan
	Change diff.Change // change processed
	Err    error       // nil when applied cleanly
}

// ApplyOptions configures ApplyWithContext.
type ApplyOptions struct {
	VerifyRowCounts    bool
	LockTimeoutSeconds int
	OnProgress         func(ProgressEvent)
}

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
type Result struct {
	Applied []diff.Change
	Skipped []diff.Warning
	Errors  []AppliedError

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
