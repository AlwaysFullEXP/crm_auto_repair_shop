package main

import (
	"net/http"
	"testing"
)

func TestBookingReservesTwoPostsAndCanBeResized(t *testing.T) {
	s := featureStore(t)
	create := func(booking string, status int) {
		t.Helper()
		featureRequest(t, s.create, "POST", "/api/orders", `{"customer":"Иван","car":"Лада",`+booking+`}`, status, nil)
	}
	create(`"visitAt":"2026-11-27T10:00","visitEndAt":"2026-11-27T09:30","workPost":1`, 400)
	create(`"visitAt":"2026-11-27T10:00","visitEndAt":"2026-11-27T11:00","workPost":3`, 400)
	create(`"visitAt":"2026-11-27T10:00","visitEndAt":"2026-11-27T11:00","workPost":1`, 201)
	create(`"visitAt":"2026-11-27T10:00","visitEndAt":"2026-11-27T11:00","workPost":2`, 201)
	create(`"visitAt":"2026-11-27T10:45","visitEndAt":"2026-11-27T11:45","workPost":1`, 409)
	create(`"visitAt":"2026-11-27T11:00","visitEndAt":"2026-11-27T12:00","workPost":1`, 201)
	create(`"visitAt":"2026-11-27T13:00"`, 201)
	create(`"visitAt":"2026-11-27T22:00","visitEndAt":"2026-11-28T08:00","workPost":2`, 201)
	create(`"visitAt":"2026-11-28T07:30","visitEndAt":"2026-11-28T08:30","workPost":2`, 409)

	patch := func(id int64, fields string, status int, result any) {
		t.Helper()
		featureRequest(t, func(w http.ResponseWriter, r *http.Request) { s.updateOrderMetadata(w, r, id) },
			"PATCH", "/api/orders/details", fields, status, result)
	}
	patch(1, `{"visitEndAt":"2026-11-27T11:15"}`, 409, nil)
	featureRequest(t, s.updateStatus, "PATCH", "/api/orders/3", `{"status":"cancelled"}`, 200, nil)
	var resized order
	patch(1, `{"visitEndAt":"2026-11-27T11:15"}`, 200, &resized)
	if resized.VisitAt != "2026-11-27T10:00" || resized.VisitEndAt != "2026-11-27T11:15" || resized.WorkPost != 1 {
		t.Fatalf("incorrect resized booking: %+v", resized)
	}
	featureRequest(t, s.updateStatus, "PATCH", "/api/orders/3", `{"status":"new"}`, 409, nil)
	patch(4, `{"visitEndAt":"2026-11-27T14:00","workPost":1}`, 200, nil)
	patch(4, `{"workPost":0}`, 200, &resized)
	if resized.VisitAt != "2026-11-27T13:00" || resized.VisitEndAt != "" || resized.WorkPost != 0 {
		t.Fatalf("visit without post was not preserved: %+v", resized)
	}
	patch(1, `{"visitAt":"","visitEndAt":"","workPost":0}`, 200, nil)
	featureRequest(t, s.updateStatus, "PATCH", "/api/orders/3", `{"status":"new"}`, 200, nil)
}

func TestCalendarBookingWithoutConcernIsSaved(t *testing.T) {
	s := featureStore(t)
	var created order
	featureRequest(t, s.create, "POST", "/api/orders",
		`{"customer":"Иван","carMake":"Лада","carModel":"Веста","visitAt":"2026-12-01T10:00","visitEndAt":"2026-12-01T11:00","workPost":2,"items":[]}`,
		201, &created)
	var orders []order
	featureRequest(t, s.list, "GET", "/api/orders", "", 200, &orders)
	if len(orders) != 1 || orders[0].ID != created.ID || orders[0].VisitAt != "2026-12-01T10:00" ||
		orders[0].VisitEndAt != "2026-12-01T11:00" || orders[0].WorkPost != 2 {
		t.Fatalf("saved booking missing from calendar data: %+v", orders)
	}
}
