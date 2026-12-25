package schema

import (
	"strings"
	"testing"
)

func TestRewrittenSourceQualifiesExplicitAmbiguousProjection(t *testing.T) {
	// Real case (VI_SAIDA): explicit projection authored when column names
	// were unambiguous, broken later by a homonymous column on the other
	// joined table.
	v := &View{
		Name:    "VI_SAIDA",
		Source:  "select LANC, movsaida.IPI from MOVSAIDA join ITEMSAIDA on a = b",
		Columns: []string{"LANC", "IPI"},
		ColumnDetail: []ViewColumn{
			{Name: "LANC", BaseField: "LANC", Context: "MOVSAIDA"},
			{Name: "IPI", BaseField: "IPI", Context: "MOVSAIDA"},
		},
	}
	got := v.RewrittenSource()
	want := `SELECT "MOVSAIDA"."LANC", "MOVSAIDA"."IPI" from MOVSAIDA join ITEMSAIDA on a = b`
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestRewrittenSourceLeavesUnionUntouched(t *testing.T) {
	v := &View{
		Name:    "VIEW_RECEBIDOS",
		Source:  "select A from T1 union all select A from T2",
		Columns: []string{"A"},
		ColumnDetail: []ViewColumn{
			{Name: "A", BaseField: "A", Context: "T1"},
		},
	}
	if got := v.RewrittenSource(); got != v.Source {
		t.Errorf("UNION source must be untouched, got %q", got)
	}
}

func TestRewrittenSourceLeavesComputedColumnsUntouched(t *testing.T) {
	v := &View{
		Name:    "V",
		Source:  "select A, B*2 from T",
		Columns: []string{"A", "X"},
		ColumnDetail: []ViewColumn{
			{Name: "A", BaseField: "A", Context: "T"},
			{Name: "X"}, // computed: no base field/context
		},
	}
	if got := v.RewrittenSource(); got != v.Source {
		t.Errorf("computed-column source must be untouched, got %q", got)
	}
}

func TestRewrittenSourceLeavesDistinctUntouched(t *testing.T) {
	v := &View{
		Name:    "V",
		Source:  "select distinct A from T",
		Columns: []string{"A"},
		ColumnDetail: []ViewColumn{
			{Name: "A", BaseField: "A", Context: "T"},
		},
	}
	if got := v.RewrittenSource(); got != v.Source {
		t.Errorf("DISTINCT source must be untouched, got %q", got)
	}
}

func TestRewrittenSourceSelectStarStillQualified(t *testing.T) {
	v := &View{
		Name:    "VI_MOVECF",
		Source:  "Select * from movecf",
		Columns: []string{"MOV_LANC"},
		ColumnDetail: []ViewColumn{
			{Name: "MOV_LANC", BaseField: "MOV_LANC", Context: "MOVECF"},
		},
	}
	got := v.RewrittenSource()
	if !strings.HasPrefix(got, `SELECT "MOVECF"."MOV_LANC" from movecf`) {
		t.Errorf("got %q", got)
	}
}

func TestRewrittenSourceFromInsideStringLiteralIgnored(t *testing.T) {
	v := &View{
		Name:    "V",
		Source:  "select A from T where B = 'select from union'",
		Columns: []string{"A"},
		ColumnDetail: []ViewColumn{
			{Name: "A", BaseField: "A", Context: "T"},
		},
	}
	got := v.RewrittenSource()
	want := `SELECT "T"."A" from T where B = 'select from union'`
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
