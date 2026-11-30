package main

import (
	"net/http"
	"reflect"
	"testing"
)

func TestRecommendationItemsWithLegacyTextAndConcurrentEdits(t *testing.T) {
	s := featureStore(t)
	featureRequest(t, s.create, "POST", "/api/orders", `{"customer":"Иван","car":"Лада","mileage":"90100","recommendations":"Проверить тормоза\nУточнить причину шума"}`, 201, nil)
	if _, err := s.db.Exec("UPDATE orders SET recommendation_items = NULL WHERE id = 1"); err != nil {
		t.Fatal(err)
	}
	patch := func(body string, code int, result any) {
		t.Helper()
		featureRequest(t, func(w http.ResponseWriter, r *http.Request) { s.updateOrderMetadata(w, r, 1) },
			"PATCH", "/api/orders/1/details", body, code, result)
	}

	var vehicleVisit order
	patch(`{"concern":"Плановое ТО"}`, 200, &vehicleVisit)
	wantLegacy := []recommendationItem{{Text: "Проверить тормоза\nУточнить причину шума", Status: "pending"}}
	if vehicleVisit.Mileage != "90100" || !reflect.DeepEqual(vehicleVisit.RecommendationItems, wantLegacy) || vehicleVisit.RecommendationsVersion != 0 {
		t.Fatalf("legacy visit: %+v", vehicleVisit)
	}

	const edited = `{"recommendationsVersion":0,"recommendationItems":[{"text":" Проверить тормоза ","status":"done"},{"text":"Проверить подшипник","status":"deferred"},{"text":"Заменить масло"}]}`
	patch(edited, 200, &vehicleVisit)
	want := []recommendationItem{{Text: "Проверить тормоза", Status: "done"}, {Text: "Проверить подшипник", Status: "deferred"}, {Text: "Заменить масло", Status: "pending"}}
	if !reflect.DeepEqual(vehicleVisit.RecommendationItems, want) || vehicleVisit.RecommendationsVersion != 1 {
		t.Fatalf("structured recommendations: %+v", vehicleVisit)
	}
	patch(edited, 200, &vehicleVisit)
	patch(`{"recommendationsVersion":0,"recommendationItems":[],"mileage":"40000"}`, 409, nil)
	patch(`{"recommendationsVersion":1,"recommendationItems":[{"text":"Проверить тормоза","status":"unknown"}]}`, 400, nil)
	patch(`{"recommendationsVersion":1,"recommendationItems":[{"text":"   ","status":"pending"}]}`, 400, nil)
	patch(`{"recommendations":"Проверить тормоза\nПроверить подшипник\nЗаменить масло","mileage":"90123"}`, 200, &vehicleVisit)
	if vehicleVisit.RecommendationsVersion != 1 || !reflect.DeepEqual(vehicleVisit.RecommendationItems, want) {
		t.Fatalf("legacy client changed statuses or version: %+v", vehicleVisit)
	}

	featureRequest(t, s.create, "POST", "/api/orders", `{"customerId":1,"vehicleId":1,"mileage":"97650","recommendationItems":[{"text":"Проверить давление","status":"pending"}]}`, 201, nil)
	var history struct{ Orders []order }
	featureRequest(t, s.customerHistory, "GET", "/api/customers/1", "", 200, &history)
	if len(history.Orders) != 2 || history.Orders[0].Mileage != "97650" || history.Orders[1].Mileage != "90123" ||
		!reflect.DeepEqual(history.Orders[1].RecommendationItems, want) || history.Orders[0].RecommendationItems[0].Text != "Проверить давление" {
		t.Fatalf("visit history: %+v", history.Orders)
	}
	patch(`{"recommendationsVersion":1,"recommendationItems":[]}`, 200, &vehicleVisit)
	if vehicleVisit.Recommendations != "" || len(vehicleVisit.RecommendationItems) != 0 || vehicleVisit.RecommendationsVersion != 2 {
		t.Fatalf("recommendation removal: %+v", vehicleVisit)
	}
}
