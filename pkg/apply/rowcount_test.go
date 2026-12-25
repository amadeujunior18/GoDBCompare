package apply

import "testing"

func TestDiffRowCountsNoDrops(t *testing.T) {
	before := map[string]int64{"A": 10, "B": 0}
	after := map[string]int64{"A": 10, "B": 0}

	drops := diffRowCounts(before, after)
	if len(drops) != 0 {
		t.Fatalf("expected no drops, got: %+v", drops)
	}
}

func TestDiffRowCountsDetectsDrop(t *testing.T) {
	before := map[string]int64{"A": 100, "B": 5}
	after := map[string]int64{"A": 98, "B": 5}

	drops := diffRowCounts(before, after)
	if len(drops) != 1 {
		t.Fatalf("expected exactly 1 drop, got: %+v", drops)
	}
	if drops[0].TableName != "A" || drops[0].Before != 100 || drops[0].After != 98 {
		t.Errorf("unexpected drop: %+v", drops[0])
	}
}

func TestDiffRowCountsTableMissingAfterCountsAsDroppedToZero(t *testing.T) {
	before := map[string]int64{"A": 3}
	after := map[string]int64{} // table vanished entirely — should never happen, but must be caught

	drops := diffRowCounts(before, after)
	if len(drops) != 1 || drops[0].TableName != "A" || drops[0].After != 0 {
		t.Fatalf("expected A to be reported as dropped to 0, got: %+v", drops)
	}
}

func TestDiffRowCountsNewTableIsNotADrop(t *testing.T) {
	before := map[string]int64{"A": 3}
	after := map[string]int64{"A": 3, "NEW_TABLE": 0}

	drops := diffRowCounts(before, after)
	if len(drops) != 0 {
		t.Fatalf("expected no drops for a brand-new table, got: %+v", drops)
	}
}
