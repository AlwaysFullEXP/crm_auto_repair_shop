package main

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestApprovalPreservesAgreedEstimate(t *testing.T) {
	s, err := loadStore(filepath.Join(t.TempDir(), "shop.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.db.Close()
	call := func(handler http.HandlerFunc, method, body string, want int) {
		t.Helper()
		r := httptest.NewRequest(method, "/api/orders/1", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		handler(w, r)
		if w.Code != want {
			t.Fatalf("got %d, want %d: %s", w.Code, want, w.Body)
		}
	}
	const original = `"items":[{"name":"Осмотр","kind":"work","quantity":1,"price":100}]`
	call(s.create, "POST", `{"customer":"Иван","car":"Лада",`+original+`}`, 201)
	approve := func(w http.ResponseWriter, r *http.Request) { s.approveEstimate(w, r, 1) }
	call(approve, "POST", "{"+original+"}", 201)
	call(approve, "POST", "{"+original+"}", 200)
	call(s.updateOrder, "PUT", `{"employeeId":0,`+strings.Replace(original, "100", "150", 1)+"}", 200)
	call(approve, "POST", "{"+original+"}", 409)
	orders, err := s.readOrders("")
	if err != nil || len(orders) != 1 || orders[0].Approval == nil || orders[0].Approval.Current || orders[0].Approval.Amount != 100 {
		t.Fatalf("unexpected approval: %+v, %v", orders, err)
	}
}
