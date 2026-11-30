package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func featureStore(t *testing.T) *store {
	t.Helper()
	s, err := loadStore(filepath.Join(t.TempDir(), "shop.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.db.Close() })
	return s
}

func featureRequest(t *testing.T, handler http.HandlerFunc, method, path, body string, status int, result any) {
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

func TestInventoryOrderLifecycle(t *testing.T) {
	s := featureStore(t)
	call := func(handler http.HandlerFunc, method, path, body string, status int) {
		t.Helper()
		featureRequest(t, handler, method, path, body, status, nil)
	}
	checkAvailable := func(want int64) {
		t.Helper()
		var parts []inventoryPart
		featureRequest(t, s.inventory, "GET", "/api/inventory", "", 200, &parts)
		if len(parts) != 1 || parts[0].Available != want {
			t.Fatalf("expected %d available, got %+v", want, parts)
		}
	}
	call(s.inventory, "POST", "/api/inventory", `{"sku":"F01","name":"Фильтр","available":2,"price":300,"cost":100}`, 201)
	const items = `[{"stockId":1,"kind":"part","name":"Фильтр","quantity":2,"price":300,"cost":100}]`
	const create = `{"customer":"Иван","car":"Лада","items":` + items + `}`
	call(s.create, "POST", "/api/orders", create, 201)
	checkAvailable(0)
	call(s.create, "POST", "/api/orders", create, 409)
	call(s.updateOrder, "PUT", "/api/orders/1", `{"employeeId":0,"items":`+items+`}`, 200)
	call(s.inventory, "PUT", "/api/inventory", `{"id":1,"sku":"F01","name":"Фильтр","available":3,"previousAvailable":2,"price":400}`, 409)
	call(s.inventory, "PUT", "/api/inventory", `{"id":1,"sku":"F01","name":"Фильтр","available":1,"previousAvailable":0,"price":400}`, 200)
	checkAvailable(1)
	call(s.updateStatus, "PATCH", "/api/orders/1", `{"status":"cancelled"}`, 200)
	checkAvailable(3)
	call(s.create, "POST", "/api/orders", create, 201)
	call(s.updateStatus, "PATCH", "/api/orders/1", `{"status":"new"}`, 409)
	orders, err := s.readOrders("")
	if err != nil || len(orders) != 2 || orders[1].Status != "cancelled" ||
		orders[1].Items[0].StockID != 1 || orders[1].Items[0].Price != 300 {
		t.Fatalf("unexpected orders after stock conflict: %+v, %v", orders, err)
	}
	call(s.updateOrder, "PUT", "/api/orders/2", `{"employeeId":0,"items":[]}`, 200)
	checkAvailable(3)
	call(s.updateStatus, "PATCH", "/api/orders/1", `{"status":"new"}`, 200)
	checkAvailable(1)
}

func TestVINSharedByVehicleAndRecommendationsStayOnOrder(t *testing.T) {
	s := featureStore(t)
	featureRequest(t, s.create, "POST", "/api/orders", `{"customer":"Иван","car":"Лада","vin":"wrong"}`, 400, nil)
	featureRequest(t, s.create, "POST", "/api/orders", `{"customer":"Иван","car":"Лада","vin":"x128bcz7890123456","recommendations":"Проверить тормоза"}`, 201, nil)
	featureRequest(t, s.create, "POST", "/api/orders", `{"customer":"Иван","car":"Лада","vin":"X128BCZ7890123456"}`, 201, nil)
	featureRequest(t, s.create, "POST", "/api/orders", `{"customer":"Иван","car":"Лада","vin":"X128BCZ7890123457"}`, 201, nil)
	patch := func(w http.ResponseWriter, r *http.Request) { s.updateOrderMetadata(w, r, 2) }
	featureRequest(t, patch, "PATCH", "/api/orders/2/details", `{"vin":"X128BCZ7890123457"}`, 409, nil)
	featureRequest(t, patch, "PATCH", "/api/orders/2/details", `{"vin":"X128BCZ7890123458","recommendations":"Заменить масло"}`, 200, nil)
	orders, err := s.readOrders("WHERE o.id IN (1, 2)")
	if err != nil || len(orders) != 2 || orders[0].VehicleID != orders[1].VehicleID ||
		orders[0].VIN != "X128BCZ7890123458" || orders[1].VIN != orders[0].VIN ||
		orders[0].Recommendations != "Заменить масло" || orders[1].Recommendations != "Проверить тормоза" {
		t.Fatalf("unexpected vehicle and recommendations: %+v, %v", orders, err)
	}
}

func TestPayrollOperationsAndLoanBalance(t *testing.T) {
	s := featureStore(t)
	featureRequest(t, s.employees, "POST", "/api/employees", `{"name":"Мастер"}`, 201, nil)
	const november = "/api/payroll/operations?employeeId=1&month=2026-11"
	const december = "/api/payroll/operations?employeeId=1&month=2026-12"
	add := func(path, body string, code int) {
		t.Helper()
		featureRequest(t, s.payrollOperations, "POST", path, body, code, nil)
	}
	add(november, `{"id":"b","kind":"bonus","day":"2026-11-05","amount":600,"reason":"Премия за работу"}`, 201)
	add(november, `{"id":"f","kind":"fine","day":"2026-11-05","amount":100,"reason":"Корректировка"}`, 201)
	add(november, `{"id":"l","kind":"loan","day":"2026-11-06","amount":800}`, 201)
	add(november, `{"id":"early","kind":"repayment","day":"2026-11-05","amount":100}`, 409)
	const repayment = `{"id":"r","kind":"repayment","day":"2026-12-01","amount":200}`
	add(december, repayment, 201)
	add(december, repayment, 200)
	add(december, `{"id":"w","kind":"withholding","day":"2026-12-02","amount":300}`, 201)
	add(december, `{"id":"excess","kind":"repayment","day":"2026-12-03","amount":301}`, 409)
	var report struct {
		Loan       int64
		Operations []payrollOperation
	}
	featureRequest(t, s.payroll, "GET", "/api/payroll?employeeId=1&month=2026-12", "", 200, &report)
	balances, err := s.readPayrollBalances()
	if err != nil || len(balances) != 1 || balances[0].Earned != 500 || balances[0].Paid != 0 ||
		balances[0].Loan != 300 || balances[0].Withheld != 300 || report.Loan != 300 || len(report.Operations) != 2 {
		t.Fatalf("unexpected payroll: %+v, %+v, %v", balances, report, err)
	}
}
