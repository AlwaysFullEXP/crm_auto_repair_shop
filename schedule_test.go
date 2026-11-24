package main

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestOrderSchedule(t *testing.T) {
	s, err := loadStore(filepath.Join(t.TempDir(), "shop.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.db.Close()
	call := func(handler http.HandlerFunc, method, path, body string, status int) {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		handler(w, r)
		if w.Code != status {
			t.Fatalf("got %d, want %d: %s", w.Code, status, w.Body)
		}
	}
	const items = `"items":[{"name":"Осмотр","kind":"work","price":100,"quantity":1}]`
	call(s.create, "POST", "/api/orders", `{"customer":"Иван","car":"Лада","visitAt":"2026-11-25T10:00","promisedAt":"2026-11-25T14:00",`+items+`}`, 201)
	call(s.updateOrder, "PUT", "/api/orders/1", `{"employeeId":0,"visitAt":"2026-11-25T15:00","promisedAt":"2026-11-25T14:00",`+items+`}`, 400)
	call(s.updateOrder, "PUT", "/api/orders/1", `{"employeeId":0,"promisedAt":"","dueOn":"2026-11-30",`+items+`}`, 200)
	orders, err := s.readOrders("")
	if err != nil {
		t.Fatal(err)
	}
	if len(orders) != 1 || orders[0].VisitAt != "2026-11-25T10:00" || orders[0].PromisedAt != "" || orders[0].DueOn != "2026-11-30" {
		t.Fatalf("unexpected schedule: %+v", orders)
	}
	call(s.updateOrder, "PUT", "/api/orders/1", `{"employeeId":0,"items":[{"name":"Фильтр","kind":"part","price":150,"quantity":2,"cost":75,"costOn":"2026-11-25"},{"name":"Доставка","kind":"expense","price":0,"quantity":1,"cost":100}]}`, 200)
	orders, err = s.readOrders("")
	if err != nil {
		t.Fatal(err)
	}
	if orders[0].Total != 300 || orders[0].Items[0].Cost == nil || *orders[0].Items[0].Cost != 75 || orders[0].Items[0].CostOn != "2026-11-25" {
		t.Fatalf("unexpected order costs: %+v", orders[0])
	}

	call(s.updateOrder, "PUT", "/api/orders/1", `{"employeeId":0,"mileage":"123456","serviceOn":"2027-01-10",`+items+`}`, 200)
	call(s.updateOrder, "PUT", "/api/orders/1", `{"employeeId":0,"mileage":"-1",`+items+`}`, 400)
	orders, err = s.readOrders("")
	if err != nil {
		t.Fatal(err)
	}
	if orders[0].Mileage != "123456" || orders[0].ServiceOn != "2027-01-10" {
		t.Fatalf("unexpected maintenance fields: %+v", orders[0])
	}
	call(s.serviceContacts, "PUT", "/api/service-contacts", `{"customerId":1,"contactedOn":"2027-01-10"}`, 200)
	call(s.serviceContacts, "PUT", "/api/service-contacts", `{"customerId":2,"contactedOn":"2027-01-10"}`, 404)
	var contactedOn string
	if err := s.db.QueryRow("SELECT contacted_on FROM service_contacts WHERE customer_id=1").Scan(&contactedOn); err != nil || contactedOn != "2027-01-10" {
		t.Fatalf("unexpected contact date: %q, %v", contactedOn, err)
	}

}

func TestQuickIntakeWithoutEstimate(t *testing.T) {
	s, err := loadStore(filepath.Join(t.TempDir(), "shop.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.db.Close()
	r := httptest.NewRequest(http.MethodPost, "/api/orders", strings.NewReader(`{"customer":"Иван","car":"Лада","concern":"Стук при торможении"}`))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.create(w, r)
	if w.Code != http.StatusCreated {
		t.Fatalf("%d: %s", w.Code, w.Body)
	}
	orders, err := s.readOrders("")
	if err != nil || len(orders) != 1 || orders[0].Concern != "Стук при торможении" || len(orders[0].Items) != 0 {
		t.Fatalf("unexpected intake: %+v, %v", orders, err)
	}
	r = httptest.NewRequest(http.MethodPatch, "/api/orders/1/details", strings.NewReader(`{"dueOn":"2026-11-25","mileage":"123"}`))
	r.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	s.updateOrderMetadata(w, r, 1)
	if w.Code != http.StatusOK {
		t.Fatalf("%d: %s", w.Code, w.Body)
	}
	orders, err = s.readOrders("")
	if err != nil || orders[0].DueOn != "2026-11-25" || orders[0].Mileage != "123" || orders[0].Concern != "Стук при торможении" || len(orders[0].Items) != 0 {
		t.Fatalf("unexpected metadata update: %+v, %v", orders, err)
	}

}
