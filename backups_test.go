package main

import (
	"bytes"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDownloadAndRestoreBackup(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "shop.sqlite3")
	s, err := loadStore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { s.db.Close() }()

	call := func(handler http.HandlerFunc, method, path, mime string, body []byte, status int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, bytes.NewReader(body))
		r.Header.Set("Content-Type", mime)
		w := httptest.NewRecorder()
		handler(w, r)
		if w.Code != status {
			t.Fatalf("%s %s: got %d, want %d: %s", method, path, w.Code, status, w.Body)
		}
		return w
	}
	const body = `{"customer":"Иван","car":"Лада","items":[{"name":"Осмотр","kind":"work","price":100,"quantity":1}]}`
	call(s.create, "POST", "/api/orders", "application/json", []byte(body), 201)
	call(s.payments, "POST", "/api/payments", "application/json", []byte(
		`{"id":"backup-payment","orderId":1,"amount":100,"paidOn":"2026-11-24"}`), 201)

	const route = "/api/backups"
	const binary = "application/octet-stream"
	download := call(s.backups, "GET", route, "", nil, 200)
	backup := download.Body.Bytes()
	if !bytes.HasPrefix(backup, []byte("SQLite format 3\x00")) ||
		!strings.Contains(download.Header().Get("Content-Disposition"), "attachment;") {
		t.Fatal("download did not return a SQLite attachment")
	}

	call(s.customerHistory, "PUT", "/api/customers/1", "application/json", []byte(`{"name":"Изменено"}`), 200)
	call(s.create, "POST", "/api/orders", "application/json", []byte(body), 201)
	call(s.backups, "POST", route, "text/plain", backup, 415)
	call(s.backups, "POST", route, binary, []byte("broken"), 400)
	call(s.backups, "POST", route, binary, backup[:len(backup)/2], 400)

	foreignPath := filepath.Join(dir, "foreign.sqlite3")
	if err := os.WriteFile(foreignPath, backup, 0600); err != nil {
		t.Fatal(err)
	}
	other, err := loadStore(foreignPath)
	if err != nil {
		t.Fatal(err)
	}
	_, err = other.db.Exec("DELETE FROM migrations WHERE name = 'legacy_orders'")
	other.db.Close()
	if err != nil {
		t.Fatal(err)
	}
	incompatible, err := os.ReadFile(foreignPath)
	if err != nil {
		t.Fatal(err)
	}
	call(s.backups, "POST", route, binary, incompatible, 400)
	orders, err := s.readOrders("")
	if err != nil || len(orders) != 2 {
		t.Fatalf("invalid restores changed the live database: %+v, %v", orders, err)
	}

	call(s.backups, "POST", route, binary, backup, 204)
	orders, err = s.readOrders("")
	if err != nil || len(orders) != 1 || orders[0].Customer != "Иван" ||
		orders[0].VehicleID == 0 || len(orders[0].Items) != 1 {
		t.Fatalf("orders were not restored: %+v, %v", orders, err)
	}
	if err := s.db.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = loadStore(path)
	if err != nil {
		t.Fatal(err)
	}
	payments := call(s.payments, "GET", "/api/payments", "", nil, 200)
	if !strings.Contains(payments.Body.String(), "backup-payment") {
		t.Fatalf("missing restored payment after restart: %s", payments.Body)
	}
}

func TestRestoreMigratesOlderBackup(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "old.sqlite3")
	old, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	if _, err := old.Exec(schema + `
		DROP TABLE vehicles;
		DROP TABLE payments;
		DROP TABLE payroll_rates;
		DROP TABLE payroll_payments;
		INSERT INTO customers VALUES (1, 'Иван', '', 'ivan');
		INSERT INTO orders VALUES (1, 1, NULL, 'Лада Веста', 'А123БВ77', 'closed', 0, '2026-11-24 08:00:00');
		ALTER TABLE orders ADD COLUMN car_make TEXT NOT NULL DEFAULT '';
		ALTER TABLE orders ADD COLUMN car_model TEXT NOT NULL DEFAULT '';
		INSERT INTO migrations VALUES ('legacy_orders'), ('vehicle_fields');
	`); err != nil {
		t.Fatal(err)
	}
	if _, err := old.Exec(`
		CREATE TABLE IF NOT EXISTS stock_moves (
 request_id TEXT PRIMARY KEY NOT NULL,
 part_id INTEGER NOT NULL REFERENCES parts(id),
 order_id INTEGER REFERENCES orders(id),
 quantity INTEGER NOT NULL,
 created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
 CHECK ((order_id IS NULL AND quantity > 0) OR (order_id IS NOT NULL AND quantity < 0))
);
CREATE INDEX IF NOT EXISTS stock_moves_part ON stock_moves(part_id, order_id);
		INSERT INTO parts VALUES (1, 'Фильтр');
		INSERT INTO stock_moves(request_id, part_id, quantity) VALUES ('legacy-receipt', 1, 3);
	`); err != nil {
		t.Fatal(err)
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	s, err := loadStore(filepath.Join(dir, "live.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.db.Close()
	cleanBackup := httptest.NewRecorder()
	s.backups(cleanBackup, httptest.NewRequest(http.MethodGet, "/api/backups", nil))
	if cleanBackup.Code != http.StatusOK {
		t.Fatal(cleanBackup.Body.String())
	}
	restore := func(backup []byte) {
		t.Helper()
		r := httptest.NewRequest(http.MethodPost, "/api/backups", bytes.NewReader(backup))
		r.Header.Set("Content-Type", "application/octet-stream")
		w := httptest.NewRecorder()
		s.backups(w, r)
		if w.Code != http.StatusNoContent {
			t.Fatalf("restore backup: %d %s", w.Code, w.Body)
		}
	}
	restore(data)
	orders, err := s.readOrders("")
	if err != nil || len(orders) != 1 || orders[0].VehicleID == 0 || orders[0].Status != "closed" ||
		orders[0].Car != "Лада Веста" || orders[0].ClosedAt != nil {
		t.Fatalf("old orders were not migrated: %+v, %v", orders, err)
	}
	var quantity int
	if err := s.db.QueryRow("SELECT quantity FROM stock_moves WHERE request_id = 'legacy-receipt'").Scan(&quantity); err != nil || quantity != 3 {
		t.Fatalf("legacy stock movement missing: %d, %v", quantity, err)
	}
	featureRequest(t, s.inventory, "POST", "/api/inventory", `{"sku":"OIL","name":"Масло","available":6,"unit":"l","price":300}`, 201, nil)
	featureRequest(t, s.create, "POST", "/api/orders", `{"customer":"Анна","car":"Лада","vin":"X128BCZ7890123456","recommendationItems":[{"text":"Заменить масло","status":"done"}],"mileage":"90123","visitAt":"2026-11-27T10:00","visitEndAt":"2026-11-27T11:30","workPost":2,"items":[{"kind":"part","stockId":1,"name":"Масло","quantity":4.125,"unit":"l","price":300}]}`, 201, nil)
	featureRequest(t, s.employees, "POST", "/api/employees", `{"name":"Мастер"}`, 201, nil)
	featureRequest(t, s.payrollOperations, "POST", "/api/payroll/operations?employeeId=1&month=2026-11", `{"id":"loan","kind":"loan","day":"2026-11-24","amount":50000}`, 201, nil)

	upgradedBackup := httptest.NewRecorder()
	s.backups(upgradedBackup, httptest.NewRequest(http.MethodGet, "/api/backups", nil))
	if upgradedBackup.Code != http.StatusOK {
		t.Fatal(upgradedBackup.Body.String())
	}
	restore(cleanBackup.Body.Bytes())
	if orders, err := s.readOrders(""); err != nil || len(orders) != 0 {
		t.Fatalf("backup without legacy table was not restored: %+v, %v", orders, err)
	}
	restore(upgradedBackup.Body.Bytes())
	orders, err = s.readOrders("WHERE o.id = 2")
	if err != nil || len(orders) != 1 || orders[0].VIN != "X128BCZ7890123456" || orders[0].Recommendations != "Заменить масло" ||
		orders[0].Mileage != "90123" || len(orders[0].RecommendationItems) != 1 || orders[0].RecommendationItems[0].Status != "done" ||
		orders[0].WorkPost != 2 || orders[0].VisitEndAt != "2026-11-27T11:30" || len(orders[0].Items) != 1 ||
		orders[0].Items[0].StockID != 1 || orders[0].Items[0].Unit != "l" || orders[0].Items[0].Quantity != 4.125 {
		t.Fatalf("upgraded order was not restored: %+v, %v", orders, err)
	}
	var stock []inventoryPart
	featureRequest(t, s.inventory, "GET", "/api/inventory", "", 200, &stock)
	if len(stock) != 1 || stock[0].Available != 1.875 || stock[0].Unit != "l" {
		t.Fatalf("incorrect stock after restore: %+v", stock)
	}
	balances, err := s.readPayrollBalances("")
	if err != nil || len(balances) != 1 || balances[0].Loan != 50000 {
		t.Fatalf("employee loan was not restored: %+v, %v", balances, err)
	}
}
