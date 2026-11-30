package main

import (
	"database/sql"
	"errors"
	"fmt"
)

const visitTimeLayout = "2006-01-02T15:04"

var errInvalidBooking = errors.New("Выберите пост и укажите окончание записи позже её начала.")
var errPostOccupied = errors.New("Выбранный пост занят")

func validateBooking(o order) error {
	if o.WorkPost == 0 && o.VisitEndAt == "" {
		return nil
	}
	if o.WorkPost < 1 || o.WorkPost > 2 || !validDateValue(visitTimeLayout, o.VisitAt) ||
		!validDateValue(visitTimeLayout, o.VisitEndAt) || o.VisitEndAt <= o.VisitAt {
		return errInvalidBooking
	}
	return nil
}

func checkBooking(tx *sql.Tx, o order) error {
	if o.WorkPost == 0 || o.Status == "cancelled" {
		return nil
	}
	var conflictID int64
	err := tx.QueryRow(`SELECT id FROM orders WHERE status <> 'cancelled' AND work_post > 0 AND work_post = ?
		AND id <> ? AND visit_at < ? AND visit_end_at > ? LIMIT 1`, o.WorkPost, o.ID, o.VisitEndAt, o.VisitAt).Scan(&conflictID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return fmt.Errorf("%w: пост %d, заказ № %d.", errPostOccupied, o.WorkPost, conflictID)
}
