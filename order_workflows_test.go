package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestOrderWorkflows(t *testing.T) {
	s, err := loadStore(filepath.Join(t.TempDir(), "shop.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.db.Close()
	call := func(t *testing.T, handler http.HandlerFunc, method, path, body string, status int, result any) {
		t.Helper()
		w := httptest.NewRecorder()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		handler(w, r)
		if w.Code != status {
			t.Fatalf("%s %s: got %d, want %d: %s", method, path, w.Code, status, w.Body)
		}
		if result != nil {
			if err := json.Unmarshal(w.Body.Bytes(), result); err != nil {
				t.Fatal(err)
			}
		}
	}

	t.Run("assignment and payroll", func(t *testing.T) {
		call(t, s.employees, "POST", "/api/employees", `{"name":"Антон"}`, 201, nil)
		call(t, s.employees, "POST", "/api/employees", `{"name":"Борис"}`, 201, nil)
		call(t, s.create, "POST", "/api/orders", `{"customer":"Иван","car":"Лада","employeeId":1}`, 201, nil)
		var saved order
		call(t, s.updateOrder, "PUT", "/api/orders/1", `{"employeeId":1,"items":[
			{"name":"Колодки","kind":"work","quantity":1,"price":50000,"employeeId":2},
			{"name":"Масло","kind":"work","quantity":1,"price":10000},
			{"name":"Осмотр","kind":"work","quantity":1,"price":10000,"employeeId":2}]}`, 200, &saved)
		if saved.Items[0].EmployeeID != 2 || saved.Items[0].Employee != "Борис" || saved.Items[1].EmployeeID != 0 {
			t.Fatalf("unexpected assignments: %+v", saved.Items)
		}
		call(t, s.updateOrder, "PUT", "/api/orders/1", `{"employeeId":1,"items":[
			{"name":"Осмотр","kind":"work","quantity":1,"price":10000,"employeeId":99}]}`, 400, nil)

		if _, err := s.db.Exec(`UPDATE orders SET status = 'closed', closed_at = '2026-12-01T10:00:00Z' WHERE id = 1;
			INSERT INTO payroll_rates VALUES (1, '2026-12', 5000), (2, '2026-12', 2500)`); err != nil {
			t.Fatal(err)
		}
		entries, err := readAccruals(s.db, "")
		if err != nil || len(entries) != 2 || entries[0].EmployeeID != 1 || entries[0].Amount != 5000 ||
			entries[1].EmployeeID != 2 || entries[1].Amount != 15000 || len(entries[1].Items) != 2 {
			t.Fatalf("unexpected accruals: %+v, %v", entries, err)
		}
		call(t, s.payroll, "POST", "/api/payroll?employeeId=2&month=2026-12",
			`{"id":"salary","kind":"payment","amount":15000,"paidOn":"2026-12-01","orderId":1}`, 201, nil)
		call(t, func(w http.ResponseWriter, r *http.Request) { s.deleteOrder(w, r, "1") },
			"DELETE", "/api/orders/1", "", 409, nil)
	})

	t.Run("deletion and identity", func(t *testing.T) {
		call(t, s.inventory, "POST", "/api/inventory", `{"sku":"A1","name":"Фильтр","available":1,"price":30000}`, 201, nil)
		const body = `{"customer":"Иван","car":"Лада","workPost":1,"visitAt":"2026-12-02T10:00","visitEndAt":"2026-12-02T11:00",
			"items":[{"name":"Осмотр","kind":"work","quantity":1,"price":10000},
			{"name":"Фильтр","kind":"part","quantity":1,"price":30000,"stockId":1}]}`
		call(t, s.create, "POST", "/api/orders", body, 201, nil)
		call(t, func(w http.ResponseWriter, r *http.Request) { s.approveEstimate(w, r, 2) },
			"POST", "/api/orders/2/approval", `{"items":[{"name":"Осмотр","kind":"work","quantity":1,"price":10000},
				{"name":"Фильтр","kind":"part","quantity":1,"price":30000}]}`, 201, nil)
		remove := func(w http.ResponseWriter, r *http.Request) { s.deleteOrder(w, r, "2") }
		call(t, remove, "DELETE", "/api/orders/2", "", 200, nil)
		call(t, remove, "DELETE", "/api/orders/2", "", 404, nil)
		var saved order
		call(t, s.create, "POST", "/api/orders", body, 201, &saved)
		if saved.ID != 3 {
			t.Fatalf("deleted order number was reused: %d", saved.ID)
		}
		call(t, s.payments, "POST", "/api/payments", `{"id":"payment","orderId":3,"amount":10000,"paidOn":"2026-12-01"}`, 201, nil)
		call(t, func(w http.ResponseWriter, r *http.Request) { s.deleteOrder(w, r, "3") },
			"DELETE", "/api/orders/3", "", 409, nil)
	})
}
