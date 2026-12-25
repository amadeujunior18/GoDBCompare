package fbclient

import (
	"strings"
	"testing"
	"time"
	"unsafe"
)

const pocDB = "D:/demoApps/go/GoDBCompare/build/testdb/poc.fdb"

func TestXSQLDALayoutMatchesFirebirdABI(t *testing.T) {
	if unsafe.Sizeof(uintptr(0)) == 8 {
		if got := unsafe.Sizeof(xsqlvar{}); got != 160 {
			t.Fatalf("64-bit xsqlvar size = %d, want 160", got)
		}
		if got := unsafe.Offsetof(xsqlda1{}.sqlvar); got != 24 {
			t.Fatalf("64-bit xsqlda1.sqlvar offset = %d, want 24", got)
		}
		if got := xsqldaLength(1); got != 184 {
			t.Fatalf("64-bit xsqldaLength(1) = %d, want 184", got)
		}
	}
}

func TestDecodeDateTimeMJD(t *testing.T) {
	// 1970-01-01 is MJD 40587; 12:34:56 is 45296 * 10000 ticks.
	got := decodeDateTime(40587, 45296*10000)
	want := time.Date(1970, time.January, 1, 12, 34, 56, 0, time.UTC)
	if !got.Equal(want) {
		t.Fatalf("decodeDateTime = %v, want %v", got, want)
	}
}

func TestPureGoReadTransactionTypesAndBounds(t *testing.T) {
	conn, err := Connect(pocDB, "SYSDBA", "masterkey", "WIN1252", "")
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer conn.Close()

	tx, err := conn.BeginRead()
	if err != nil {
		t.Fatalf("BeginRead: %v", err)
	}
	defer tx.Rollback()

	// Near-64KB query must succeed without corruption.
	paddingComment := "/*" + strings.Repeat("A", 60_000) + "*/"
	sql := "SELECT " + paddingComment + " CAST('2026-12-25' AS DATE), 42 FROM RDB$DATABASE"
	rows, err := tx.Query(sql)
	if err != nil {
		t.Fatalf("Query ~60KB: %v", err)
	}
	defer rows.Close()

	if !rows.Next() {
		t.Fatalf("expected 1 row, err=%v", rows.Err())
	}
	var dt time.Time
	var num int64
	if err := rows.Scan(&dt, &num); err != nil {
		t.Fatalf("Scan: %v", err)
	}
	if num != 42 || dt.Year() != 2026 || dt.Month() != time.December || dt.Day() != 25 {
		t.Fatalf("unexpected row values: dt=%v num=%d", dt, num)
	}

	// Over-64KB SQL must return an explicit validation error rather than truncating via uint16 wrap.
	overLimitSQL := "SELECT /*" + strings.Repeat("B", 70_000) + "*/ 1 FROM RDB$DATABASE"
	if _, err := tx.Query(overLimitSQL); err == nil {
		t.Fatalf("expected explicit error for SQL > 65535 bytes")
	}
	if err := tx.ExecuteDDL(overLimitSQL); err == nil {
		t.Fatalf("expected explicit error for ExecuteDDL > 65535 bytes")
	}

	// Statement errors must properly free statement handles and decode Firebird error text.
	for i := 0; i < 15; i++ {
		if _, err := tx.Query("SELECT INVALID_COL_XYZ FROM RDB$DATABASE"); err == nil {
			t.Fatalf("expected syntax/column error on invalid query")
		}
	}
}
