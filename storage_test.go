package main

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCustomerHistorySurvivesMigrationAndRestart(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "shop.sqlite3")
	legacy := `[{"id":7,"customer":"Иван","phone":"+7 900 100-00-00","car":"Лада","status":"closed","total":10000,"createdAt":"2026-11-24T08:00:00Z","items":[{"name":"Диагностика","kind":"work","quantity":1,"price":10000}]}]`
	if err := os.WriteFile(filepath.Join(dir, "orders.json"), []byte(legacy), 0600); err != nil {
		t.Fatal(err)
	}
	s, err := loadStore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { s.db.Close() }()
	call := func(handler http.HandlerFunc, method, path, body string, want int, result any) {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: got %d, want %d: %s", method, path, w.Code, want, w.Body)
		}
		if err := json.Unmarshal(w.Body.Bytes(), result); err != nil {
			t.Fatal(err)
		}
	}

	var existing customer
	call(s.customers, "POST", "/api/customers", `{"name":" иван ","phone":"79001000000"}`, 201, &existing)
	if existing.Name != "Иван" || existing.ID != 1 {
		t.Fatalf("customer was duplicated: %+v", existing)
	}
	var worker employee
	call(s.employees, "POST", "/api/employees", `{"name":"Мастер"}`, 201, &worker)
	var saved order
	call(s.create, "POST", "/api/orders", `{"customerId":1,"employeeId":1,"carMake":" Лада ","carModel":" Веста ","items":[{"name":"Фильтр","kind":"part","price":12000,"quantity":2}]}`, 201, &saved)
	if saved.ID != 8 || saved.EmployeeID != worker.ID || saved.Total != 24000 || saved.Car != "Лада Веста" {
		t.Fatalf("unexpected saved order: %+v", saved)
	}
	call(s.updateStatus, "PATCH", "/api/orders/8", `{"status":"ready"}`, 200, &saved)

	var newOrder order
	call(s.create, "POST", "/api/orders", `{"customer":"Олег","car":"ГАЗ","items":[{"name":"Осмотр","kind":"work","price":100,"quantity":1}]}`, 201, &newOrder)
	if newOrder.CustomerID == 0 || newOrder.CustomerID == existing.ID {
		t.Fatalf("new customer was not created: %+v", newOrder)
	}
	s.db.Close()
	reopened, err := loadStore(path)
	if err != nil {
		t.Fatal(err)
	}
	s = reopened
	var history struct {
		Orders []order
	}
	call(s.customerHistory, "GET", "/api/customers/1", "", 200, &history)
	if len(history.Orders) != 2 || history.Orders[0].Status != "ready" || history.Orders[0].Employee != "Мастер" ||
		history.Orders[0].CarMake != "Лада" || history.Orders[0].CarModel != "Веста" ||
		history.Orders[1].Car != "Лада" || history.Orders[1].CarMake != "" || history.Orders[1].CarModel != "" ||
		len(history.Orders[0].Items) != 1 || history.Orders[0].Items[0].Name != "Фильтр" || history.Orders[1].ID != 7 {
		t.Fatalf("unexpected history after restart: %+v", history.Orders)
	}
	var part string
	if err := s.db.QueryRow("SELECT name FROM parts").Scan(&part); err != nil || part != "Фильтр" {
		t.Fatalf("part was not catalogued: %q, %v", part, err)
	}
}

func TestVehicleFieldsMigrateExistingDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shop.sqlite3")
	db, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(schema + `
		INSERT INTO migrations VALUES ('legacy_orders');
		INSERT INTO customers(id, name, identity_key) VALUES (1, 'Иван', 'ivan');
		INSERT INTO orders(id, customer_id, car, plate, status, total, created_at)
			VALUES (1, 1, 'Land Rover Range Rover', '', 'closed', 0, '2026-11-24 08:00:00');
	`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	s, err := loadStore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.db.Close()
	orders, err := s.readOrders("")
	if err != nil {
		t.Fatal(err)
	}
	if len(orders) != 1 || orders[0].Car != "Land Rover Range Rover" || orders[0].CarMake != "" || orders[0].CarModel != "" {
		t.Fatalf("unexpected orders after migration: %+v", orders)
	}
}
