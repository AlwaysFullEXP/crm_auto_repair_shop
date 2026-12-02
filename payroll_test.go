package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestPayrollAccrualsAndBalances(t *testing.T) {
	s, err := loadStore(filepath.Join(t.TempDir(), "shop.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.db.Close()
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
	for _, name := range []string{"Антон", "Борис", "Вадим"} {
		call(s.employees, "POST", "/api/employees", `{"name":"`+name+`"}`, 201, nil)
	}
	const orderBody = `{"employeeId":1,"customer":"Иван","car":"Лада","items":[
		{"name":"Работа","kind":"work","price":50000,"quantity":2},
		{"name":"Запчасть","kind":"part","price":30000,"quantity":1}]}`
	for i := 0; i < 6; i++ {
		call(s.create, "POST", "/api/orders", orderBody, 201, nil)
	}
	if _, err := s.db.Exec(`
		UPDATE orders SET status = 'closed', created_at = '2026-10-31T00:00:00Z',
			closed_at = '2026-11-01T00:00:00Z' WHERE id = 1;
		UPDATE orders SET status = 'closed', closed_at = '2026-12-01T00:00:00Z' WHERE id = 2;
		UPDATE orders SET status = 'cancelled' WHERE id = 3;
		UPDATE orders SET status = 'closed', employee_id = 2, closed_at = '2026-11-01T00:00:00Z' WHERE id = 4;
		UPDATE orders SET status = 'closed', employee_id = 3 WHERE id = 5;
	`); err != nil {
		t.Fatal(err)
	}

	const november = "/api/payroll?employeeId=1&month=2026-11"
	const december = "/api/payroll?employeeId=1&month=2026-12"
	call(s.payroll, "PUT", november, `{"rate":10001}`, 400, nil)
	call(s.payroll, "PUT", november, `{"rate":5000}`, 200, nil)
	call(s.payroll, "PUT", december, `{"rate":2500}`, 200, nil)

	const advance = `{"id":"advance","kind":"advance","amount":30000,"paidOn":"2026-12-02"}`
	call(s.payroll, "POST", november, advance, 201, nil)
	call(s.payroll, "POST", november, advance, 200, nil)
	call(s.payroll, "POST", december, advance, 409, nil)
	call(s.payroll, "POST", december, `{"id":"salary","kind":"payment","amount":10000,"paidOn":"2026-12-15"}`, 201, nil)

	const linkedPayment = `{"id":"linked","kind":"payment","amount":5000,"paidOn":"2026-12-20","orderId":1}`
	call(s.payroll, "POST", "/api/payroll?employeeId=2&month=2026-11", linkedPayment, 400, nil)
	call(s.payroll, "POST", november, linkedPayment, 201, nil)
	if _, err := s.db.Exec("UPDATE order_items SET name = 'Обновлённая работа' WHERE order_id = 1 AND kind = 'work'"); err != nil {
		t.Fatal(err)
	}
	call(s.payroll, "POST", november, linkedPayment, 200, nil)
	call(s.payroll, "DELETE", november+"&paymentId=linked", "", 200, nil)

	var report struct {
		payrollOpening
		Rate       *int64
		Accruals   []payrollAccrual
		Payments   []payrollEntry
		Operations []payrollOperation
	}
	call(s.payroll, "GET", november, "", 200, &report)
	if report.Rate == nil || *report.Rate != 5000 || len(report.Accruals) != 1 ||
		report.Accruals[0].OrderID != 1 || report.Accruals[0].Work != 100000 ||
		report.Accruals[0].Amount != 50000 || len(report.Accruals[0].Items) != 1 ||
		len(report.Payments) != 2 || report.Payments[1].Amount != 30000 || report.Payments[1].OrderID != 0 ||
		report.Payments[0].OrderID != 1 || report.Payments[0].Work != "Работа" || report.Payments[0].VoidedAt == "" {
		t.Fatalf("unexpected November payroll: %+v", report)
	}
	call(s.payroll, "GET", december, "", 200, &report)
	if len(report.Accruals) != 1 || report.Accruals[0].Amount != 25000 || report.Balance != 20000 {
		t.Fatalf("new rate did not take effect: %+v", report)
	}
	call(s.payrollOperations, "POST", "/api/payroll/operations?employeeId=1&month=2026-12",
		`{"id":"bonus","kind":"bonus","reason":"Премия","amount":700,"day":"2027-01-03"}`, 201, nil)
	call(s.payroll, "GET", "/api/payroll?employeeId=1", "", 200, &report)
	if len(report.Accruals) != 2 || len(report.Payments) != 3 || len(report.Operations) != 1 ||
		report.Payments[0].Month != "2026-11" || report.Operations[0].Month != "2026-12" {
		t.Fatalf("unexpected employee history: %+v", report)
	}
	var income []payrollAccrual
	call(s.payrollAccruals, "GET", "/api/payroll/accruals", "", 200, &income)
	if len(income) != 3 || income[0].Day != "2026-12-01" || income[0].Amount != 25000 ||
		income[1].Rate != nil || income[2].Amount != 50000 || len(income[2].Items) != 0 {
		t.Fatalf("unexpected income deductions: %+v", income)
	}
	var balances []payrollBalance
	call(s.payrollBalances, "GET", "/api/payroll/balances", "", 200, &balances)
	if len(balances) != 3 || balances[0].Earned != 75700 || balances[0].Paid != 40000 ||
		balances[0].Incomplete || !balances[1].Incomplete || !balances[2].Incomplete {
		t.Fatalf("unexpected employee balances: %+v", balances)
	}
	call(s.payrollBalances, "GET", "/api/payroll/balances?month=2026-11", "", 200, &balances)
	if len(balances) != 3 || balances[0].Earned != 50000 || balances[0].Paid != 30000 || !balances[1].Incomplete {
		t.Fatalf("unexpected November summary: %+v", balances)
	}
	call(s.payrollBalances, "GET", "/api/payroll/balances?month=2026-12", "", 200, &balances)
	if len(balances) != 3 || balances[0].Earned != 25700 || balances[0].Paid != 10000 || balances[0].Balance != 20000 || !balances[1].Incomplete {
		t.Fatalf("unexpected December summary: %+v", balances)
	}
	const linkSalary = `{"orderId":2}`
	call(s.payroll, "PATCH", november+"&paymentId=salary", linkSalary, 404, nil)
	var linked payrollEntry
	call(s.payroll, "PATCH", december+"&paymentId=salary", linkSalary, 200, &linked)
	call(s.payroll, "PATCH", december+"&paymentId=salary", linkSalary, 200, nil)
	call(s.payroll, "PATCH", december+"&paymentId=salary", `{"orderId":1}`, 409, nil)
	if linked.OrderID != 2 || linked.Work != "Работа" || linked.Amount != 10000 || linked.Month != "2026-12" {
		t.Fatalf("unexpected link to a previous payment: %+v", linked)
	}
	call(s.payrollBalances, "GET", "/api/payroll/balances?month=2026-12", "", 200, &balances)
	if balances[0].Paid != 10000 {
		t.Fatalf("linking a payment changed the amount paid: %+v", balances)
	}
}

func TestVoidPayrollPaymentPreservesHistory(t *testing.T) {
	s := featureStore(t)
	if _, err := s.db.Exec("INSERT INTO employees(id, name) VALUES (1, 'Иван')"); err != nil {
		t.Fatal(err)
	}
	const path = "/api/payroll?employeeId=1&month=2026-12"
	const payment = `{"id":"advance","kind":"advance","paidOn":"2026-12-01","amount":1500,"reason":"За диагностику"}`
	featureRequest(t, s.payroll, "POST", path, payment, 201, nil)
	var voided, repeated payrollEntry
	featureRequest(t, s.payroll, "DELETE", path+"&paymentId=advance", "", 200, &voided)
	featureRequest(t, s.payroll, "DELETE", path+"&paymentId=advance", "", 200, &repeated)
	featureRequest(t, s.payroll, "POST", path, payment, 409, nil)
	var report struct{ Payments []payrollEntry }
	featureRequest(t, s.payroll, "GET", path, "", 200, &report)
	if voided.VoidedAt == "" || voided != repeated || voided.Amount != 1500 ||
		voided.Reason != "За диагностику" || len(report.Payments) != 1 || report.Payments[0].Month != "2026-12" || report.Payments[0].VoidedAt != voided.VoidedAt {
		t.Fatalf("unexpected payment history: %+v, %+v", voided, report.Payments)
	}
	balances, err := s.readPayrollBalances("")
	if err != nil || len(balances) != 1 || balances[0].Paid != 0 {
		t.Fatalf("unexpected balances: %+v, %v", balances, err)
	}
}

func TestPayrollOpeningAcrossEmptyMonths(t *testing.T) {
	s := featureStore(t)
	if _, err := s.db.Exec("INSERT INTO employees(id, name) VALUES (1, 'Иван')"); err != nil {
		t.Fatal(err)
	}
	const november = "/api/payroll?employeeId=1&month=2026-11"
	featureRequest(t, s.payroll, "POST", november,
		`{"id":"advance","kind":"advance","paidOn":"2026-12-01","amount":1500}`, 201, nil)
	const operations = "/api/payroll/operations?employeeId=1&month=2026-12"
	featureRequest(t, s.payrollOperations, "POST", operations,
		`{"id":"loan","kind":"loan","day":"2026-12-01","amount":5000}`, 201, nil)
	featureRequest(t, s.payrollOperations, "POST", operations,
		`{"id":"withholding","kind":"withholding","day":"2026-12-02","amount":200}`, 201, nil)
	featureRequest(t, s.payrollOperations, "POST", operations,
		`{"id":"bonus","kind":"bonus","day":"2026-12-02","amount":400,"reason":"Премия"}`, 201, nil)

	const february = "/api/payroll?employeeId=1&month=2027-02"
	var report struct {
		payrollOpening
		Payments   []payrollEntry
		Operations []payrollOperation
		Loan       int64
	}
	featureRequest(t, s.payroll, "GET", february, "", 200, &report)
	if report.Balance != -1300 || report.Loan != 4800 || len(report.Payments) != 0 || len(report.Operations) != 0 {
		t.Fatalf("unexpected February payroll: %+v", report)
	}
	featureRequest(t, s.payroll, "DELETE", november+"&paymentId=advance", "", 200, nil)
	featureRequest(t, s.payroll, "GET", february, "", 200, &report)
	if report.Balance != 200 {
		t.Fatalf("voided advance still affects later months: %+v", report)
	}
}
