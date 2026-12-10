package main

import (
	"encoding/json"
	"fmt"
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
	t.Run("credit closure and payment deletion", func(t *testing.T) {
		var saved order
		call(t, s.create, "POST", "/api/orders", `{"customer":"Иван","car":"Лада","employeeId":1,
			"items":[{"name":"Осмотр","kind":"work","price":10000,"quantity":1}]}`, 201, &saved)
		orderURL := fmt.Sprintf("/api/orders/%d", saved.ID)
		call(t, s.updateStatus, "PATCH", orderURL, `{"status":"ready"}`, 200, nil)
		const paymentsURL = "/api/payments"
		paymentBody := func(id string, amount int64) string {
			return fmt.Sprintf(`{"id":%q,"orderId":%d,"amount":%d,"paidOn":"2026-12-10"}`, id, saved.ID, amount)
		}
		deleteURL := func(id string) string {
			return fmt.Sprintf("%s?orderId=%d&paymentId=%s", paymentsURL, saved.ID, id)
		}

		call(t, s.payments, "POST", paymentsURL, paymentBody("mistake", 4000), 201, nil)
		var removed paymentDeletion
		call(t, s.payments, "DELETE", deleteURL("mistake"), "", 200, &removed)
		if removed.ID != "mistake" || removed.OrderID != saved.ID || removed.OrderStatus != "ready" {
			t.Fatalf("unexpected deletion receipt: %+v", removed)
		}
		call(t, s.payments, "DELETE", deleteURL("mistake"), "", 200, nil)

		var closed order
		call(t, s.updateStatus, "PATCH", orderURL, `{"status":"closed","closeOnCredit":true}`, 200, &closed)
		if closed.Status != "closed" || closed.ClosedAt == nil {
			t.Fatalf("order did not close on credit: %+v", closed)
		}
		if _, err := s.db.Exec("INSERT INTO payroll_rates VALUES (1, ?, 5000) ON CONFLICT DO NOTHING", closed.ClosedAt.Format("2006-01")); err != nil {
			t.Fatal(err)
		}
		checkAccrual := func() {
			t.Helper()
			entries, err := readAccruals(s.db, "AND o.id = ?", closed.ID)
			if err != nil || len(entries) != 1 || entries[0].Amount != 5000 || entries[0].EmployeeID != 1 {
				t.Fatalf("unexpected accrual for closed credit order: %+v, %v", entries, err)
			}
		}
		checkAccrual()

		call(t, s.payments, "POST", paymentsURL, paymentBody("mistake-after-close", 10000), 201, nil)
		call(t, s.payments, "DELETE", deleteURL("mistake-after-close"), "", 200, &removed)
		if removed.OrderStatus != "closed" {
			t.Fatalf("deleting payment reopened the order: %+v", removed)
		}
		checkAccrual()

		call(t, s.payments, "POST", paymentsURL, paymentBody("adjusted", 2000), 201, nil)
		refund := fmt.Sprintf(`{"id":"refund","orderId":%d,"amount":500,"paidOn":"2026-12-10",
			"originalId":"adjusted","kind":"refund","reason":"Возврат"}`, saved.ID)
		call(t, s.payments, "POST", paymentsURL, refund, 201, nil)
		call(t, s.payments, "DELETE", deleteURL("adjusted"), "", 409, nil)
		var history []payment
		call(t, s.payments, "GET", paymentsURL, "", 200, &history)
		var count int
		var paid int64
		for _, record := range history {
			if record.OrderID == saved.ID {
				count++
				paid += record.Amount
			}
		}
		if count != 2 || paid != 1500 {
			t.Fatalf("unexpected payment history for the order: %+v", history)
		}
	})

}
