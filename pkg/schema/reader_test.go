package schema_test

import (
	"testing"

	"godbcompare/internal/fbclient"
	"godbcompare/pkg/schema"
)

const testDatabase = "D:/demoApps/go/GoDBCompare/build/testdb/poc.fdb"

func mustConnect(t *testing.T) *fbclient.Connection {
	t.Helper()
	conn, err := fbclient.Connect(testDatabase, "SYSDBA", "masterkey", "", "")
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { conn.Close() })
	return conn
}

func TestReadTablesColumnsDomains(t *testing.T) {
	conn := mustConnect(t)

	s, err := schema.Read(conn)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}

	dom, ok := s.Domains["DOM_MONEY"]
	if !ok {
		t.Fatalf("expected domain DOM_MONEY, got domains: %v", keys(s.Domains))
	}
	if !dom.NotNull {
		t.Errorf("DOM_MONEY: expected NotNull=true")
	}
	if dom.DefaultSource == "" {
		t.Errorf("DOM_MONEY: expected non-empty DefaultSource")
	}
	if dom.Scale != -2 {
		t.Errorf("DOM_MONEY: expected scale -2, got %d", dom.Scale)
	}

	table, ok := s.Tables["CUSTOMERS"]
	if !ok {
		t.Fatalf("expected table CUSTOMERS, got tables: %v", keys(s.Tables))
	}
	if len(table.ColumnOrder) != 4 {
		t.Fatalf("expected 4 columns, got %d (%v)", len(table.ColumnOrder), table.ColumnOrder)
	}

	id, ok := table.Columns["ID"]
	if !ok || !id.NotNull {
		t.Errorf("ID: expected NOT NULL column, got %+v", id)
	}

	name, ok := table.Columns["NAME"]
	if !ok || !name.NotNull || name.Length != 60 {
		t.Errorf("NAME: expected NOT NULL VARCHAR(60), got %+v", name)
	}

	balance, ok := table.Columns["BALANCE"]
	if !ok {
		t.Fatalf("expected BALANCE column")
	}
	if balance.DomainName != "DOM_MONEY" {
		t.Errorf("BALANCE: expected domain DOM_MONEY, got %q", balance.DomainName)
	}
	if !balance.NotNull {
		t.Errorf("BALANCE: expected effective NotNull=true inherited from domain DOM_MONEY")
	}

	createdAt, ok := table.Columns["CREATED_AT"]
	if !ok || createdAt.DefaultSource == "" {
		t.Errorf("CREATED_AT: expected a default source, got %+v", createdAt)
	}
}

func TestReadTableIsEmpty(t *testing.T) {
	conn := mustConnect(t)

	s, err := schema.Read(conn)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}

	// CUSTOMERS has one row inserted by build/testdb/seed_phase_isempty.sql.
	if customers, ok := s.Tables["CUSTOMERS"]; !ok || customers.IsEmpty {
		t.Errorf("CUSTOMERS: expected IsEmpty=false (has a row), got %+v (ok=%v)", customers, ok)
	}
	// ORDERS has never had a row inserted.
	if orders, ok := s.Tables["ORDERS"]; !ok || !orders.IsEmpty {
		t.Errorf("ORDERS: expected IsEmpty=true (no rows), got %+v (ok=%v)", orders, ok)
	}
}

func TestReadGeneratorsIndexesConstraints(t *testing.T) {
	conn := mustConnect(t)

	s, err := schema.Read(conn)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}

	if _, ok := s.Generators["GEN_CUSTOMERS_ID"]; !ok {
		t.Errorf("expected generator GEN_CUSTOMERS_ID, got: %v", keys(s.Generators))
	}

	idx, ok := s.Indexes["IDX_ORDERS_AMOUNT"]
	if !ok {
		t.Fatalf("expected index IDX_ORDERS_AMOUNT, got: %v", keys(s.Indexes))
	}
	if idx.TableName != "ORDERS" || len(idx.Columns) != 1 || idx.Columns[0] != "AMOUNT" {
		t.Errorf("IDX_ORDERS_AMOUNT: unexpected %+v", idx)
	}

	pk, ok := s.Constraints["PK_ORDERS"]
	if !ok || pk.Type != "PRIMARY KEY" || len(pk.Columns) != 1 || pk.Columns[0] != "ID" {
		t.Errorf("PK_ORDERS: unexpected %+v (ok=%v)", pk, ok)
	}

	fk, ok := s.Constraints["FK_ORDERS_CUSTOMER"]
	if !ok {
		t.Fatalf("expected constraint FK_ORDERS_CUSTOMER, got: %v", keys(s.Constraints))
	}
	if fk.Type != "FOREIGN KEY" || fk.TableName != "ORDERS" {
		t.Errorf("FK_ORDERS_CUSTOMER: unexpected type/table %+v", fk)
	}
	if len(fk.Columns) != 1 || fk.Columns[0] != "CUSTOMER_ID" {
		t.Errorf("FK_ORDERS_CUSTOMER: unexpected own columns %+v", fk.Columns)
	}
	if fk.RefTableName != "CUSTOMERS" || len(fk.RefColumns) != 1 || fk.RefColumns[0] != "ID" {
		t.Errorf("FK_ORDERS_CUSTOMER: unexpected ref table/columns %+v", fk)
	}
	if fk.DeleteRule != "CASCADE" {
		t.Errorf("FK_ORDERS_CUSTOMER: expected DeleteRule=CASCADE, got %q", fk.DeleteRule)
	}

	chk, ok := s.Constraints["CHK_ORDERS_AMOUNT"]
	if !ok || chk.Type != "CHECK" {
		t.Fatalf("expected CHECK constraint CHK_ORDERS_AMOUNT, got %+v (ok=%v)", chk, ok)
	}
	if chk.CheckSource == "" {
		t.Errorf("CHK_ORDERS_AMOUNT: expected non-empty CheckSource")
	}
}

func TestReadTriggersProceduresViews(t *testing.T) {
	conn := mustConnect(t)

	s, err := schema.Read(conn)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}

	trg, ok := s.Triggers["POC_TRG"]
	if !ok {
		t.Fatalf("expected trigger POC_TRG, got: %v", keys(s.Triggers))
	}
	if trg.MultiEvent {
		t.Errorf("POC_TRG: expected single-event, got MultiEvent=true (RawType=%d)", trg.RawType)
	}
	if trg.Phase != "BEFORE" || trg.Event != "INSERT" {
		t.Errorf("POC_TRG: expected BEFORE INSERT, got phase=%q event=%q (raw=%d)", trg.Phase, trg.Event, trg.RawType)
	}
	if trg.TableName != "POC_PHASE1" {
		t.Errorf("POC_TRG: expected table POC_PHASE1, got %q", trg.TableName)
	}

	multi, ok := s.Triggers["T_BIU"]
	if !ok {
		t.Fatalf("expected trigger T_BIU, got: %v", keys(s.Triggers))
	}
	if !multi.MultiEvent {
		t.Errorf("T_BIU: expected MultiEvent=true (raw=%d)", multi.RawType)
	}

	proc, ok := s.Procedures["GET_CUSTOMER_BALANCE"]
	if !ok {
		t.Fatalf("expected procedure GET_CUSTOMER_BALANCE, got: %v", keys(s.Procedures))
	}
	if len(proc.InputParams) != 1 || proc.InputParams[0].Name != "P_ID" {
		t.Errorf("GET_CUSTOMER_BALANCE: unexpected input params %+v", proc.InputParams)
	}
	if len(proc.OutputParams) != 1 || proc.OutputParams[0].Name != "P_BALANCE" {
		t.Errorf("GET_CUSTOMER_BALANCE: unexpected output params %+v", proc.OutputParams)
	}
	if proc.Source == "" {
		t.Errorf("GET_CUSTOMER_BALANCE: expected non-empty Source")
	}

	view, ok := s.Views["V_CUSTOMERS_WITH_ORDERS"]
	if !ok {
		t.Fatalf("expected view V_CUSTOMERS_WITH_ORDERS, got: %v", keys(s.Views))
	}
	if len(view.Columns) != 3 {
		t.Errorf("V_CUSTOMERS_WITH_ORDERS: expected 3 columns, got %v", view.Columns)
	}
	if view.Source == "" {
		t.Errorf("V_CUSTOMERS_WITH_ORDERS: expected non-empty Source")
	}
}

func keys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
