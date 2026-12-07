package main

import (
	"net/http"
	"testing"
)

func TestEditVehicleOnExistingOrder(t *testing.T) {
	s := featureStore(t)
	featureRequest(t, s.create, "POST", "/api/orders", `{"customer":"Иван","car":"Лада","plate":"А123ВС77","items":[]}`, 201, nil)
	featureRequest(t, s.create, "POST", "/api/orders", `{"customer":"Иван","car":"Лада","plate":"А123ВС77","items":[]}`, 201, nil)
	patch := func(w http.ResponseWriter, r *http.Request) { s.updateOrderMetadata(w, r, 1) }
	featureRequest(t, patch, "PATCH", "/api/orders/1/details", `{"carMake":"Тойота"}`, 400, nil)
	featureRequest(t, patch, "PATCH", "/api/orders/1/details", `{"car":"   "}`, 400, nil)

	var updated order
	featureRequest(t, patch, "PATCH", "/api/orders/1/details", `{"carMake":"Тойота","carModel":"Камри","plate":"Х456УХ77"}`, 200, &updated)
	if updated.Car != "Тойота Камри" || updated.CarMake != "Тойота" || updated.CarModel != "Камри" || updated.Plate != "Х456УХ77" {
		t.Fatalf("unexpected vehicle in response: %+v", updated)
	}
	orders, err := s.readOrders("")
	if err != nil || len(orders) != 2 {
		t.Fatalf("unexpected orders: %+v, %v", orders, err)
	}
	for _, o := range orders {
		if o.Car != "Тойота Камри" || o.CarMake != "Тойота" || o.CarModel != "Камри" || o.Plate != "Х456УХ77" ||
			o.VehicleID != updated.VehicleID {
			t.Fatalf("vehicle edit not applied to all orders: %+v", o)
		}
	}
	var car, make, model, plate, key string
	err = s.db.QueryRow("SELECT car, car_make, car_model, plate, COALESCE(identity_key, '') FROM vehicles WHERE id = ?", updated.VehicleID).
		Scan(&car, &make, &model, &plate, &key)
	if err != nil || car != "Тойота Камри" || make != "Тойота" || model != "Камри" || plate != "Х456УХ77" || key != vehicleIdentityKey("Х456УХ77", "Тойота Камри") {
		t.Fatalf("vehicle card not updated: %q %q %q %q %q, %v", car, make, model, plate, key, err)
	}
	// Новый заказ с той же машиной привязывается к той же карточке.
	var created order
	featureRequest(t, s.create, "POST", "/api/orders", `{"customer":"Иван","car":"Тойота Камри","plate":"Х456УХ77","items":[]}`, 201, &created)
	if created.VehicleID != updated.VehicleID {
		t.Fatalf("new order joined vehicle %d instead of %d", created.VehicleID, updated.VehicleID)
	}
	// Повторное сохранение без изменений не ломает заказ.
	featureRequest(t, patch, "PATCH", "/api/orders/1/details", `{"carMake":"Тойота","carModel":"Камри","plate":"Х456УХ77","vin":""}`, 200, nil)
}

func TestEditVehicleTextAndConflicts(t *testing.T) {
	s := featureStore(t)
	featureRequest(t, s.create, "POST", "/api/orders", `{"customer":"Иван","car":"Лада","plate":"А123ВС77","items":[]}`, 201, nil)
	featureRequest(t, s.create, "POST", "/api/orders", `{"customer":"Иван","car":"Форд","plate":"В222УС77","items":[]}`, 201, nil)
	patch := func(w http.ResponseWriter, r *http.Request) { s.updateOrderMetadata(w, r, 2) }
	// Госномер и название заняты другой машиной клиента.
	featureRequest(t, patch, "PATCH", "/api/orders/2/details", `{"plate":"А123ВС77","car":"Лада"}`, 409, nil)
	// Название можно исправить, сохранив отдельную карточку.
	var updated order
	featureRequest(t, patch, "PATCH", "/api/orders/2/details", `{"car":"Форд Фокус"}`, 200, &updated)
	if updated.Car != "Форд Фокус" || updated.Plate != "В222УС77" {
		t.Fatalf("text car edit failed: %+v", updated)
	}
	orders, err := s.readOrders("WHERE o.id = 2")
	if err != nil || len(orders) != 1 || orders[0].Car != "Форд Фокус" {
		t.Fatalf("unexpected order after edit: %+v, %v", orders, err)
	}
	// Пробег и другие поля карточки сохраняются при правке автомобиля.
	featureRequest(t, patch, "PATCH", "/api/orders/2/details", `{"car":"Форд Фокус","mileage":"150000"}`, 200, nil)
	orders, err = s.readOrders("WHERE o.id = 2")
	if err != nil || len(orders) != 1 || orders[0].Mileage != "150000" {
		t.Fatalf("other details lost: %+v, %v", orders, err)
	}
}
