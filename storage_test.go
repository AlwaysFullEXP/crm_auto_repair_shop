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
			VALUES (1, 1, 'Land Rover Range Rover', 'А123БВ77', 'closed', 0, '2026-11-24 08:00:00'),
			       (2, 1, 'Land Rover Range Rover', 'а123бв 77', 'new', 0, '2026-11-24 09:00:00');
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
	if len(orders) != 2 || orders[0].VehicleID == 0 || orders[0].VehicleID != orders[1].VehicleID || orders[0].Car != "Land Rover Range Rover" || orders[0].CarMake != "" || orders[0].CarModel != "" || orders[1].ClosedAt != nil {
		t.Fatalf("unexpected orders after migration: %+v", orders)
	}
}

func TestOrderEditAndCancellationPreserveHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shop.sqlite3")
	s, err := loadStore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { s.db.Close() }()

	call := func(handler http.HandlerFunc, method, path, body string, status int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		handler(w, r)
		if w.Code != status {
			t.Fatalf("%s %s: got %d, want %d: %s", method, path, w.Code, status, w.Body)
		}
		return w
	}

	call(s.employees, "POST", "/api/employees", `{"name":"Мастер"}`, 201)
	created := call(s.create, "POST", "/api/orders", `{"customer":"Иван","car":"Лада","items":[{"name":"Осмотр","kind":"work","price":100,"quantity":1}]}`, 201)
	var original order
	if err := json.Unmarshal(created.Body.Bytes(), &original); err != nil {
		t.Fatal(err)
	}
	const route = "/api/orders/1"
	const edit = `{"employeeId":1,"items":[{"name":"Осмотр","kind":"work","price":250,"quantity":2},{"name":"Фильтр","kind":"part","price":300,"quantity":1}]}`
	saved := call(s.updateOrder, "PUT", route, edit, 200)
	var updated order
	if err := json.Unmarshal(saved.Body.Bytes(), &updated); err != nil {
		t.Fatal(err)
	}
	if updated.Total != 800 || updated.Employee != "Мастер" || !updated.CreatedAt.Equal(original.CreatedAt) || updated.Status != original.Status {
		t.Fatalf("unexpected saved order: %+v", updated)
	}

	call(s.updateOrder, "PUT", route, `{"employeeId":99,"items":[{"name":"Осмотр","kind":"work","price":1,"quantity":1}]}`, 400)
	call(s.updateOrder, "PUT", route, `{"employeeId":0}`, 400)
	call(s.updateOrder, "PUT", "/api/orders/99", edit, 404)
	if _, err := s.db.Exec(`CREATE TRIGGER reject_item BEFORE INSERT ON order_items
		WHEN NEW.position = 1 BEGIN SELECT RAISE(ABORT, 'test write failure'); END`); err != nil {
		t.Fatal(err)
	}
	call(s.updateOrder, "PUT", route, `{"employeeId":0,"items":[{"name":"Замена","kind":"work","price":1,"quantity":1},{"name":"Масло","kind":"part","price":1,"quantity":1}]}`, 500)
	call(s.updateStatus, "PATCH", route, `{"status":"cancelled"}`, 200)

	if err := s.db.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = loadStore(path)
	if err != nil {
		t.Fatal(err)
	}
	response := call(s.customerHistory, "GET", "/api/customers/1", "", 200)
	var history struct{ Orders []order }
	if err := json.Unmarshal(response.Body.Bytes(), &history); err != nil {
		t.Fatal(err)
	}
	if len(history.Orders) != 1 {
		t.Fatalf("unexpected history: %+v", history.Orders)
	}
	o := history.Orders[0]
	if o.ID != original.ID || o.CustomerID != original.CustomerID || o.Car != original.Car ||
		o.Status != "cancelled" || o.EmployeeID != 1 || o.Total != 800 || len(o.Items) != 2 ||
		o.Items[0].Quantity != 2 || o.Items[0].Price != 250 || o.Items[1].Name != "Фильтр" {
		t.Fatalf("unexpected order after restart: %+v", o)
	}
}

func TestPaymentsAndOrderClosingPersist(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shop.sqlite3")
	s, err := loadStore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if s != nil {
			s.db.Close()
		}
	}()
	call := func(handler http.HandlerFunc, method, url, body string, status int, result any) {
		t.Helper()
		r := httptest.NewRequest(method, url, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		handler(w, r)
		if w.Code != status {
			t.Fatalf("%s %s: got %d, want %d: %s", method, url, w.Code, status, w.Body)
		}
		if result != nil {
			if err := json.Unmarshal(w.Body.Bytes(), result); err != nil {
				t.Fatal(err)
			}
		}
	}

	call(s.create, "POST", "/api/orders", `{"customer":"Иван","car":"Лада","items":[{"name":"Осмотр","kind":"work","price":900,"quantity":1}]}`, 201, nil)
	const paymentsURL = "/api/payments"
	const orderURL = "/api/orders/1"
	const closeOrder = `{"status":"closed"}`
	call(s.updateStatus, "PATCH", orderURL, closeOrder, 409, nil)
	call(s.updateStatus, "PATCH", orderURL, `{"status":"partial"}`, 409, nil)
	const advance = `{"id":"advance","orderId":1,"amount":400,"paidOn":"2026-11-23"}`
	call(s.payments, "POST", paymentsURL, advance, 201, nil)
	call(s.payments, "POST", paymentsURL, advance, 200, nil)
	call(s.payments, "POST", paymentsURL, `{"id":"advance","orderId":1,"amount":401,"paidOn":"2026-11-23"}`, 409, nil)
	call(s.payments, "POST", paymentsURL, `{"id":"invalid","orderId":1,"amount":500,"paidOn":"2026-02-30"}`, 400, nil)
	call(s.payments, "POST", paymentsURL, `{"id":"zero","orderId":1,"amount":0,"paidOn":"2026-11-24"}`, 400, nil)
	call(s.payments, "POST", paymentsURL, `{"id":"missing","orderId":99,"amount":500,"paidOn":"2026-11-24"}`, 404, nil)

	call(s.updateStatus, "PATCH", orderURL, closeOrder, 409, nil)
	var unpaid []order
	call(s.list, "GET", "/api/orders", "", 200, &unpaid)
	if len(unpaid) != 1 || unpaid[0].Status != "new" || unpaid[0].ClosedAt != nil {
		t.Fatalf("unpaid order changed: %+v", unpaid)
	}
	var ready order
	call(s.updateStatus, "PATCH", orderURL, `{"status":"ready"}`, 200, &ready)
	if ready.Status != "partial" || ready.ClosedAt != nil {
		t.Fatalf("expected partial payment on ready order: %+v", ready)
	}

	// Simulate reopening a database from before the partial payment status existed.
	if _, err := s.db.Exec(`UPDATE orders SET status = 'ready' WHERE id = 1;
		DELETE FROM migrations WHERE name = 'order_partial_payment'`); err != nil {
		t.Fatal(err)
	}
	if err := s.initializeSchema(); err != nil {
		t.Fatal(err)
	}
	var receipt paymentReceipt
	call(s.payments, "POST", paymentsURL, advance, 200, &receipt)
	if receipt.OrderStatus != "partial" {
		t.Fatalf("expected migrated partial order status on retry: %+v", receipt)
	}

	call(s.updateOrder, "PUT", orderURL, `{"employeeId":0,"items":[{"name":"Осмотр","kind":"work","price":400,"quantity":1}]}`, 200, &ready)
	if ready.Status != "ready" {
		t.Fatalf("expected ready status after reducing the total: %+v", ready)
	}
	call(s.updateOrder, "PUT", orderURL, `{"employeeId":0,"items":[{"name":"Осмотр","kind":"work","price":1000,"quantity":1}]}`, 200, &ready)
	if ready.Status != "partial" {
		t.Fatalf("expected partial status after increasing the total: %+v", ready)
	}

	call(s.payments, "POST", paymentsURL, `{"id":"installment","orderId":1,"amount":100,"paidOn":"2026-11-24"}`, 201, &receipt)
	if receipt.OrderStatus != "partial" {
		t.Fatalf("expected partial status after an installment: %+v", receipt)
	}
	call(s.payments, "POST", paymentsURL, `{"id":"balance","orderId":1,"amount":500,"paidOn":"2026-11-24"}`, 201, &receipt)
	if receipt.OrderStatus != "ready" {
		t.Fatalf("expected ready status after full payment: %+v", receipt)
	}
	var first, repeated, reopened, closed order
	call(s.updateStatus, "PATCH", orderURL, closeOrder, 200, &first)
	call(s.updateStatus, "PATCH", orderURL, closeOrder, 200, &repeated)
	call(s.updateStatus, "PATCH", orderURL, `{"status":"active"}`, 200, &reopened)
	call(s.updateStatus, "PATCH", orderURL, closeOrder, 200, &closed)
	if first.ClosedAt == nil || repeated.ClosedAt == nil || !first.ClosedAt.Equal(*repeated.ClosedAt) ||
		reopened.ClosedAt != nil || closed.ClosedAt == nil || closed.ClosedAt.Before(*first.ClosedAt) {
		t.Fatalf("unexpected closing dates: %v, %v, %v, %v", first.ClosedAt, repeated.ClosedAt, reopened.ClosedAt, closed.ClosedAt)
	}
	call(s.updateOrder, "PUT", orderURL, `{"employeeId":0,"items":[{"name":"Осмотр","kind":"work","price":1050,"quantity":1}]}`, 200, &repeated)
	if repeated.Status != "closed" || repeated.ClosedAt == nil || !repeated.ClosedAt.Equal(*closed.ClosedAt) || repeated.Total != 1050 {
		t.Fatalf("unexpected edited closed order: %+v", repeated)
	}
	call(s.updateOrder, "PUT", orderURL, `{"employeeId":0,"items":[{"name":"Осмотр","kind":"work","price":850,"quantity":1}]}`, 200, nil)
	call(s.create, "POST", "/api/orders", `{"customer":"Олег","car":"ГАЗ","items":[{"name":"Осмотр","kind":"work","price":0,"quantity":1}]}`, 201, nil)
	call(s.updateStatus, "PATCH", "/api/orders/2", closeOrder, 200, nil)

	if err := s.db.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = loadStore(path)
	if err != nil {
		t.Fatal(err)
	}
	var payments []payment
	call(s.payments, "GET", paymentsURL, "", 200, &payments)
	if len(payments) != 3 ||
		payments[0] != (payment{ID: "balance", OrderID: 1, Amount: 500, PaidOn: "2026-11-24"}) ||
		payments[1] != (payment{ID: "installment", OrderID: 1, Amount: 100, PaidOn: "2026-11-24"}) ||
		payments[2] != (payment{ID: "advance", OrderID: 1, Amount: 400, PaidOn: "2026-11-23"}) {
		t.Fatalf("unexpected payments after restart: %+v", payments)
	}
	var history struct{ Orders []order }
	call(s.customerHistory, "GET", "/api/customers/1", "", 200, &history)
	if len(history.Orders) != 1 || history.Orders[0].ClosedAt == nil ||
		!history.Orders[0].ClosedAt.Equal(*closed.ClosedAt) || history.Orders[0].Total != 850 {
		t.Fatalf("unexpected history after restart: %+v", history.Orders)
	}
	const refund = `{"id":"refund","orderId":1,"originalId":"balance","kind":"refund","reason":"Возврат","amount":300,"paidOn":"2026-11-25"}`
	var refundReceipt paymentReceipt
	call(s.payments, "POST", paymentsURL, refund, 201, &refundReceipt)
	if refundReceipt.Amount != -300 || refundReceipt.OrderStatus != "closed" {
		t.Fatalf("unexpected refund: %+v", refundReceipt)
	}
	call(s.payments, "POST", paymentsURL, refund, 200, nil)
	call(s.payments, "POST", paymentsURL, strings.Replace(refund, `"id":"refund"`, `"id":"duplicate"`, 1), 409, nil)
	call(s.updateStatus, "PATCH", orderURL, `{"status":"ready"}`, 200, nil)
	call(s.updateStatus, "PATCH", orderURL, closeOrder, 409, nil)

}

func TestSavedVehiclesAndCustomerEdits(t *testing.T) {
	s, err := loadStore(filepath.Join(t.TempDir(), "shop.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.db.Close()

	call := func(handler http.HandlerFunc, method, path, body string, status int, result any) {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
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

	const items = `,"items":[{"name":"Осмотр","kind":"work","price":100,"quantity":1}]}`
	var first, second, repeat order
	call(s.create, "POST", "/api/orders", `{"customer":"Иван","car":"Лада Веста"`+items, 201, &first)
	call(s.create, "POST", "/api/orders", `{"customerId":1,"car":"Лада Веста"`+items, 201, &second)
	call(s.create, "POST", "/api/orders", `{"customerId":1,"vehicleId":1,"car":"Подмена"`+items, 201, &repeat)
	if first.VehicleID == 0 || second.VehicleID == first.VehicleID || repeat.VehicleID != first.VehicleID || repeat.Car != first.Car {
		t.Fatalf("unexpected vehicle links: %d, %d, %+v", first.VehicleID, second.VehicleID, repeat)
	}
	call(s.customers, "POST", "/api/customers", `{"name":"Олег","phone":"123"}`, 201, nil)
	call(s.create, "POST", "/api/orders", `{"customerId":2,"vehicleId":1`+items, 400, nil)
	call(s.customerHistory, "PUT", "/api/customers/1", `{"name":"Олег","phone":"123"}`, 409, nil)
	call(s.customerHistory, "PUT", "/api/customers/1", `{"name":" "}`, 400, nil)
	call(s.customerHistory, "PUT", "/api/customers/99", `{"name":"Иван"}`, 404, nil)
	call(s.customerHistory, "PUT", "/api/customers/1", `{"name":" Иван Петров ","phone":" +7 900 "}`, 200, nil)
	var history struct {
		customer
		Orders []order
	}
	call(s.customerHistory, "GET", "/api/customers/1", "", 200, &history)
	if history.Name != "Иван Петров" || history.Phone != "+7 900" || len(history.Orders) != 3 {
		t.Fatalf("unexpected customer history: %+v", history)
	}
	for _, o := range history.Orders {
		if o.CustomerID != first.CustomerID || o.Customer != history.Name || o.Phone != history.Phone {
			t.Fatalf("unexpected customer after edit: %+v", o)
		}
	}
	var found customer
	call(s.customers, "POST", "/api/customers", `{"name":"иван петров","phone":"7900"}`, 201, &found)
	if found.ID != first.CustomerID {
		t.Fatalf("updated identity did not match: %+v", found)
	}
}
