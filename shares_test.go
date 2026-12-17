package main

import (
	"encoding/json"

	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestSplitAndFleet(t *testing.T) {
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

	for _, name := range []string{"Антон", "Борис"} {
		call(t, s.employees, "POST", "/api/employees", `{"name":"`+name+`"}`, 201, nil)
	}
	const items = `"items":[{"kind":"work","name":"Ремонт","quantity":1,"price":1000000,"split":{"rate":5000,"shares":[{"employeeId":1,"percent":6000,"amount":42},{"employeeId":2,"percent":4000}]}}]}`
	var saved order
	call(t, s.create, "POST", "/api/orders", `{"customer":"Иван","car":"Лада","plate":"А123","vin":"12345678901234567",`+items, 201, &saved)
	if saved.Items[0].Split.Shares[0].Amount != 300000 {
		t.Fatal(saved)
	}
	if _, err := s.db.Exec("UPDATE orders SET status='closed',closed_at='2026-12-01T00:00:00Z'"); err != nil {
		t.Fatal(err)
	}
	check := func(first, second int64) {
		a, err := readAccruals(s.db, "")
		if err != nil || len(a) != 2 || a[0].Amount != first || a[1].Amount != second || a[1].EmployeeID != 2 {
			t.Fatalf("%+v %v", a, err)
		}
	}
	check(300000, 200000)
	const body = `{"splitAuthor":"Иван","employeeId":1,` + items
	for _, bad := range []string{strings.Replace(body, "4000", "3999", 1), strings.Replace(body, `"employeeId":2`, `"employeeId":1`, 1), strings.Replace(body, "5000", "10001", 1)} {
		call(t, s.updateOrder, "PUT", "/api/orders/1", bad, 400, nil)
	}
	call(t, s.updateOrder, "PUT", "/api/orders/1", strings.Replace(body, "5000", "2500", 1), 200, &saved)
	check(150000, 100000)
	if len(saved.SplitHistory) != 1 || saved.SplitHistory[0].Author != "Иван" || saved.SplitHistory[0].Works[0].Split.Rate != 5000 {
		t.Fatal(saved)
	}
	call(t, s.archiveVehicle, "DELETE", "/api/vehicles/1", `{"customerId":2}`, 404, nil)
	call(t, s.archiveVehicle, "DELETE", "/api/vehicles/1", `{"customerId":1}`, 200, nil)
	call(t, s.create, "POST", "/api/orders", `{"customerId":1,"vehicleId":1}`, 400, nil)
	call(t, s.create, "POST", "/api/orders", `{"customerId":1,"car":"Лада","plate":"А123","vin":"12345678901234567"}`, 201, nil)
	orders, err := s.readOrders("WHERE o.id=1")
	if err != nil || len(orders) != 1 || !orders[0].VehicleArchived || orders[0].VIN != "12345678901234567" {
		t.Fatal(orders, err)
	}
	check(150000, 100000)
}
