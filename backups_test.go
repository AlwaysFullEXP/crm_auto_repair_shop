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
	r := httptest.NewRequest(http.MethodPost, "/api/backups", bytes.NewReader(data))
	r.Header.Set("Content-Type", "application/octet-stream")
	w := httptest.NewRecorder()
	s.backups(w, r)
	if w.Code != http.StatusNoContent {
		t.Fatalf("restore old backup: %d %s", w.Code, w.Body)
	}
	orders, err := s.readOrders("")
	if err != nil || len(orders) != 1 || orders[0].VehicleID == 0 || orders[0].Status != "closed" ||
		orders[0].Car != "Лада Веста" || orders[0].ClosedAt != nil {
		t.Fatalf("old orders were not migrated: %+v, %v", orders, err)
	}
}
