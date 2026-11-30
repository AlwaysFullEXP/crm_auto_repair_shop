package main

import (
	"errors"
	"net/http"
	"strings"
)

func (s *store) updateOrderMetadata(w http.ResponseWriter, r *http.Request, id int64) {
	if r.Method != http.MethodPatch {
		w.Header().Set("Allow", "PATCH")
		fail(w, 405, "Метод не поддерживается.")
		return
	}
	var fields struct {
		VIN             *string `json:"vin"`
		Recommendations *string `json:"recommendations"`
		VisitAt         *string `json:"visitAt"`
		VisitEndAt      *string `json:"visitEndAt"`
		WorkPost        *int    `json:"workPost"`
		PromisedAt      *string `json:"promisedAt"`
		DueOn           *string `json:"dueOn"`
		Mileage         *string `json:"mileage"`
		ServiceOn       *string `json:"serviceOn"`
		Concern         *string `json:"concern"`
	}
	if decode(w, r, &fields) != nil {
		fail(w, 400, "Проверьте данные заказа.")
		return
	}
	tx, err := s.db.Begin()
	if err != nil {
		internalError(w, err)
		return
	}
	defer tx.Rollback()
	orders, err := readOrders(tx, "WHERE o.id = ?", id)
	if err != nil {
		internalError(w, err)
		return
	}
	if len(orders) == 0 {
		fail(w, 404, "Заказ-наряд не найден.")
		return
	}
	current := orders[0]
	if fields.VisitAt != nil {
		current.VisitAt = *fields.VisitAt
	}
	if fields.WorkPost != nil {
		current.WorkPost = *fields.WorkPost
		if current.WorkPost == 0 {
			current.VisitEndAt = ""
		}
	}
	if fields.VisitEndAt != nil {
		current.VisitEndAt = *fields.VisitEndAt
	}
	if fields.PromisedAt != nil {
		current.PromisedAt = *fields.PromisedAt
	}
	if fields.DueOn != nil {
		current.DueOn = *fields.DueOn
	}
	if fields.Mileage != nil {
		current.Mileage = *fields.Mileage
	}
	if fields.ServiceOn != nil {
		current.ServiceOn = *fields.ServiceOn
	}
	if fields.Concern != nil {
		current.Concern = strings.TrimSpace(*fields.Concern)
	}
	if len(current.Concern) > 4000 {
		fail(w, 400, "Сократите описание обращения.")
		return
	}
	if fields.Recommendations != nil {
		current.Recommendations = strings.TrimSpace(*fields.Recommendations)
	}
	if fields.VIN != nil {
		current.VIN = normalizeVIN(*fields.VIN)
	}
	if !validateVehicleAndRecommendations(w, current) {
		return
	}
	if fields.VIN != nil {
		var duplicate bool
		err = tx.QueryRow("SELECT EXISTS(SELECT 1 FROM vehicles WHERE customer_id = ? AND vin = ? AND vin <> '' AND id <> ?)", current.CustomerID, current.VIN, current.VehicleID).Scan(&duplicate)
		if err != nil {
			internalError(w, err)
			return
		}
		if duplicate || current.VehicleID == 0 {
			fail(w, 409, "Не удалось изменить VIN. Проверьте, не указан ли он у другого автомобиля клиента.")
			return
		}
		if _, err = tx.Exec("UPDATE vehicles SET vin = ? WHERE id = ?", current.VIN, current.VehicleID); err != nil {
			internalError(w, err)
			return
		}
	}
	if !validateSchedule(w, &current) || !validateDue(w, &current) || !validateService(w, &current) {
		return
	}
	if err := validateBooking(current); err != nil {
		fail(w, 400, err.Error())
		return
	}
	if err := checkBooking(tx, current); err != nil {
		if errors.Is(err, errPostOccupied) {
			fail(w, 409, err.Error())
		} else {
			internalError(w, err)
		}
		return
	}
	_, err = tx.Exec("UPDATE orders SET visit_at=?, visit_end_at=?, work_post=?, promised_at=?, due_on=?, mileage=?, service_on=?, concern=?, recommendations=? WHERE id=?",
		current.VisitAt, current.VisitEndAt, current.WorkPost, current.PromisedAt, current.DueOn, current.Mileage, current.ServiceOn, current.Concern, current.Recommendations, id)
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		internalError(w, err)
		return
	}
	respond(w, 200, current)
}
