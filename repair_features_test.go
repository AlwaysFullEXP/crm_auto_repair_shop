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
	checkAvailable := func(want float64) {
		t.Helper()
		var parts []inventoryPart
		featureRequest(t, s.inventory, "GET", "/api/inventory", "", 200, &parts)
		if len(parts) != 1 || parts[0].Available != want {
			t.Fatalf("expected %g available, got %+v", want, parts)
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

func TestInventoryOilUsesExactMilliliters(t *testing.T) {
	s := featureStore(t)
	const path = "/api/inventory"
	featureRequest(t, s.inventory, "POST", path, `{"sku":"OIL","name":"Масло 5W-30","available":10.125,"price":19999}`, 400, nil)
	featureRequest(t, s.inventory, "POST", path, `{"sku":"OIL","name":"Масло 5W-30","unit":"l","available":10.1251,"price":19999}`, 400, nil)
	featureRequest(t, s.inventory, "POST", path, `{"sku":"OIL","name":"Масло 5W-30","available":10,"price":19999}`, 201, nil)
	featureRequest(t, s.inventory, "PUT", path, `{"id":1,"sku":"OIL","name":"Масло 5W-30","unit":"l","available":10.125,"previousAvailable":10,"previousUnit":"pcs","price":19999}`, 200, nil)

	const orderPath = "/api/orders"
	const prefix = `{"customer":"Иван","car":"Лада","items":`
	featureRequest(t, s.create, "POST", orderPath, prefix+`[{"stockId":1,"kind":"part","name":"Масло","quantity":1,"price":19999}]}`, 409, nil)
	const oil = `[{"stockId":1,"kind":"part","name":"Масло","quantity":4.275,"unit":"l","price":19999}]`
	var created order
	featureRequest(t, s.create, "POST", orderPath, prefix+oil+`}`, 201, &created)
	if created.Total != 85496 || created.Items[0].Quantity != 4.275 || created.Items[0].Unit != "l" {
		t.Fatalf("incorrect oil line: %+v", created)
	}
	var milliliters int64
	if err := s.db.QueryRow("SELECT quantity FROM order_items WHERE order_id = 1").Scan(&milliliters); err != nil || milliliters != 4275 {
		t.Fatalf("expected 4275 milliliters, got %d, %v", milliliters, err)
	}
	approve := func(w http.ResponseWriter, r *http.Request) { s.approveEstimate(w, r, 1) }
	featureRequest(t, approve, "POST", "/api/orders/1/approval", `{"items":`+oil+`}`, 201, nil)
	featureRequest(t, s.inventory, "PUT", path, `{"id":1,"sku":"OIL","name":"Масло","unit":"pcs","available":6,"previousAvailable":5.85,"price":19999}`, 409, nil)
	featureRequest(t, s.create, "POST", orderPath, prefix+`[{"stockId":1,"kind":"part","name":"Масло","quantity":5.851,"unit":"l","price":19999}]}`, 409, nil)
	featureRequest(t, s.create, "POST", orderPath, prefix+`[{"stockId":1,"kind":"part","name":"Масло","quantity":0.005,"unit":"l","price":100}]}`, 201, &created)
	if created.Total != 1 {
		t.Fatalf("round half a kopeck: %d", created.Total)
	}
	var parts []inventoryPart
	featureRequest(t, s.inventory, "GET", path, "", 200, &parts)
	if len(parts) != 1 || parts[0].Available != 5.845 || parts[0].Unit != "l" {
		t.Fatalf("incorrect fractional stock: %+v", parts)
	}
	featureRequest(t, s.updateStatus, "PATCH", "/api/orders/1", `{"status":"cancelled"}`, 200, nil)
	featureRequest(t, s.inventory, "GET", path, "", 200, &parts)
	if len(parts) != 1 || parts[0].Available != 10.12 {
		t.Fatalf("wrong stock after cancelling order: %+v", parts)
	}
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
	balances, err := s.readPayrollBalances("")
	if err != nil || len(balances) != 1 || balances[0].Earned != 500 || balances[0].Paid != 0 ||
		balances[0].Loan != 300 || balances[0].Withheld != 300 || report.Loan != 300 || len(report.Operations) != 2 {
		t.Fatalf("unexpected payroll: %+v, %+v, %v", balances, report, err)
	}
}

func TestArchiveInventoryKeepsOrderItems(t *testing.T) {
	s := featureStore(t)
	featureRequest(t, s.inventory, "POST", "/api/inventory", `{"sku":"A","name":"Масло","unit":"l","available":3,"price":100}`, 201, nil)
	const create = `{"customer":"Иван","car":"Лада","items":[{"kind":"part","name":"Масло","stockId":1,"unit":"l","quantity":1.5,"price":100}]}`
	featureRequest(t, s.create, "POST", "/api/orders", create, 201, nil)
	featureRequest(t, s.inventory, "DELETE", "/api/inventory?id=1", "", 200, nil)
	featureRequest(t, s.inventory, "DELETE", "/api/inventory?id=1", "", 200, nil)
	var parts []inventoryPart
	featureRequest(t, s.inventory, "GET", "/api/inventory", "", 200, &parts)
	orders, err := s.readOrders("")
	if err != nil {
		t.Fatal(err)
	}
	if len(parts) != 0 || len(orders) != 1 || len(orders[0].Items) != 1 {
		t.Fatalf("unexpected stock or orders: %+v, %+v", parts, orders)
	}
	item := orders[0].Items[0]
	if item.StockID != 0 || item.Quantity != 1.5 || item.Unit != "l" || orders[0].Total != 150 {
		t.Fatalf("archived part changed order history: %+v", item)
	}
	featureRequest(t, s.create, "POST", "/api/orders", create, 409, nil)
}

func TestVoidPayrollBonusPreservesHistory(t *testing.T) {
	s := featureStore(t)
	featureRequest(t, s.employees, "POST", "/api/employees", `{"name":"Мастер"}`, 201, nil)
	const path = "/api/payroll/operations?employeeId=1&month=2026-11"
	const bonus = `{"id":"bonus","kind":"bonus","day":"2026-12-01","amount":600,"reason":"Премия за работу"}`
	featureRequest(t, s.payrollOperations, "POST", path, bonus, 201, nil)
	featureRequest(t, s.payrollOperations, "POST", path,
		`{"id":"fine","kind":"fine","day":"2026-12-01","amount":100,"reason":"Штраф"}`, 201, nil)
	featureRequest(t, s.payrollOperations, "DELETE", path+"&operationId=fine", "", 404, nil)
	var first, repeated payrollOperation
	featureRequest(t, s.payrollOperations, "DELETE", path+"&operationId=bonus", "", 200, &first)
	featureRequest(t, s.payrollOperations, "DELETE", path+"&operationId=bonus", "", 200, &repeated)
	featureRequest(t, s.payrollOperations, "POST", path, bonus, 409, nil)
	var report struct{ Operations []payrollOperation }
	featureRequest(t, s.payroll, "GET", "/api/payroll?employeeId=1", "", 200, &report)
	if first != repeated || first.VoidedAt == "" || first.Amount != 600 || first.Reason != "Премия за работу" ||
		len(report.Operations) != 2 || report.Operations[1] != first {
		t.Fatalf("unexpected bonus history: %+v, %+v", first, report.Operations)
	}
	for _, month := range []string{"", "2026-11"} {
		balances, err := s.readPayrollBalances(month)
		if err != nil || len(balances) != 1 || balances[0].Earned != -100 {
			t.Fatalf("unexpected balances for %q: %+v, %v", month, balances, err)
		}
	}
	var adjustments []struct{ Amount int64 }
	featureRequest(t, s.payrollAdjustments, "GET", "/api/payroll/adjustments", "", 200, &adjustments)
	if len(adjustments) != 1 || adjustments[0].Amount != -100 {
		t.Fatalf("unexpected income adjustments: %+v", adjustments)
	}
}
