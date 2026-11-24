package main

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestStockReservationAndIssue(t *testing.T) {
	s, err := loadStore(filepath.Join(t.TempDir(), "shop.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.db.Close()
	call := func(handler http.HandlerFunc, method, url, body string, want int) {
		t.Helper()
		r := httptest.NewRequest(method, url, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		handler(w, r)
		if w.Code != want {
			t.Fatalf("got %d, want %d: %s", w.Code, want, w.Body)
		}
	}
	const order = `{"customer":"Иван","car":"Лада","items":[{"name":"Фильтр","kind":"part","quantity":2,"price":100}]}`
	call(s.create, "POST", "/api/orders", order, 201)
	call(s.create, "POST", "/api/orders", order, 201)
	call(s.stock, "POST", "/api/stock", `{"id":"receipt","name":"Фильтр","quantity":2}`, 201)
	const issue = `{"id":"issue","name":"Фильтр","orderId":2,"quantity":1}`
	call(s.stock, "POST", "/api/stock", issue, 409)
	call(s.updateStatus, "PATCH", "/api/orders/1", `{"status":"cancelled"}`, 200)
	call(s.stock, "POST", "/api/stock", issue, 201)
	call(s.stock, "POST", "/api/stock", issue, 200)
	parts, err := readStock(s.db)
	if err != nil {
		t.Fatal(err)
	}
	if len(parts) != 1 || parts[0].OnHand != 1 || len(parts[0].Orders) != 1 || parts[0].Orders[0] != (stockDemand{OrderID: 2, Needed: 1, Reserved: 1}) {
		t.Fatalf("unexpected stock: %+v", parts)
	}
}
