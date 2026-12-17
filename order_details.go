package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"strings"
)

func (s *store) updateOrderMetadata(w http.ResponseWriter, r *http.Request, id int64) {
	if r.Method != http.MethodPatch {
		w.Header().Set("Allow", "PATCH")
		fail(w, 405, "Метод не поддерживается.")
		return
	}
	var fields struct {
		VIN                    *string               `json:"vin"`
		Car                    *string               `json:"car"`
		CarMake                *string               `json:"carMake"`
		CarModel               *string               `json:"carModel"`
		Plate                  *string               `json:"plate"`
		Recommendations        *string               `json:"recommendations"`
		RecommendationItems    *[]recommendationItem `json:"recommendationItems"`
		RecommendationsVersion *int64                `json:"recommendationsVersion"`
		VisitAt                *string               `json:"visitAt"`
		VisitEndAt             *string               `json:"visitEndAt"`
		WorkPost               *int                  `json:"workPost"`
		PromisedAt             *string               `json:"promisedAt"`
		DueOn                  *string               `json:"dueOn"`
		Mileage                *string               `json:"mileage"`
		ServiceOn              *string               `json:"serviceOn"`
		Concern                *string               `json:"concern"`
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
	if fields.RecommendationItems != nil || (fields.Recommendations != nil && strings.TrimSpace(*fields.Recommendations) != current.Recommendations) {
		items := current.RecommendationItems
		replacement := []recommendationItem{}
		if fields.RecommendationItems != nil {
			replacement = *fields.RecommendationItems
		} else {
			replacement = legacyRecommendations(*fields.Recommendations)
		}
		if err := setRecommendations(&current, replacement); err != nil {
			fail(w, 400, err.Error())
			return
		}
		if !reflect.DeepEqual(items, current.RecommendationItems) {
			if fields.RecommendationsVersion != nil && *fields.RecommendationsVersion != current.RecommendationsVersion {
				fail(w, 409, "Рекомендации изменились. Загрузите актуальный заказ перед редактированием.")
				return
			}
			current.RecommendationsVersion++
		}
	}
	if fields.VIN != nil {
		current.VIN = normalizeVIN(*fields.VIN)
	}
	if !validateVIN(w, current.VIN) {
		return
	}
	if fields.VIN != nil {
		var duplicate bool
		err = tx.QueryRow("SELECT EXISTS(SELECT 1 FROM vehicles WHERE customer_id = ? AND vin = ? AND archived=0 AND vin <> '' AND id <> ?)", current.CustomerID, current.VIN, current.VehicleID).Scan(&duplicate)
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
	if err := updateOrderVehicle(tx, &current, fields.Car, fields.CarMake, fields.CarModel, fields.Plate); err != nil {
		switch {
		case errors.Is(err, errInvalidVehicle):
			fail(w, 400, err.Error())
		case errors.Is(err, errVehicleConflict):
			fail(w, 409, err.Error())
		default:
			internalError(w, err)
		}
		return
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
	recommendationJSON, err := json.Marshal(current.RecommendationItems)
	if err != nil {
		internalError(w, err)
		return
	}
	_, err = tx.Exec(`UPDATE orders SET visit_at=?, visit_end_at=?, work_post=?, promised_at=?, due_on=?, mileage=?, service_on=?, concern=?,
		recommendations=?, recommendation_items=?, recommendations_version=? WHERE id=?`, current.VisitAt, current.VisitEndAt, current.WorkPost,
		current.PromisedAt, current.DueOn, current.Mileage, current.ServiceOn, current.Concern, current.Recommendations, string(recommendationJSON), current.RecommendationsVersion, id)
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		internalError(w, err)
		return
	}
	respond(w, 200, current)
}
