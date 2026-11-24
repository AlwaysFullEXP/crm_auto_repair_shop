package main

import (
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
		VisitAt    *string `json:"visitAt"`
		PromisedAt *string `json:"promisedAt"`
		DueOn      *string `json:"dueOn"`
		Mileage    *string `json:"mileage"`
		ServiceOn  *string `json:"serviceOn"`
		Concern    *string `json:"concern"`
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
	if !validateSchedule(w, &current) || !validateDue(w, &current) || !validateService(w, &current) {
		return
	}
	_, err = tx.Exec("UPDATE orders SET visit_at=?, promised_at=?, due_on=?, mileage=?, service_on=?, concern=? WHERE id=?",
		current.VisitAt, current.PromisedAt, current.DueOn, current.Mileage, current.ServiceOn, current.Concern, id)
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		internalError(w, err)
		return
	}
	respond(w, 200, current)
}
