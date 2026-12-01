package main

import (
	"errors"
	"net/http"
	"strconv"
)

var errOrderHasTransactions = errors.New("Заказ-наряд связан с финансовыми или складскими операциями. Его можно отменить, чтобы сохранить историю.")

func (s *store) deleteOrder(w http.ResponseWriter, r *http.Request, rawID string) {
	id, err := strconv.ParseInt(rawID, 10, 64)
	if err != nil || id < 1 {
		fail(w, http.StatusBadRequest, "Проверьте номер заказ-наряда.")
		return
	}
	switch err := s.removeOrder(id); {
	case errors.Is(err, errOrderNotFound):
		fail(w, http.StatusNotFound, "Заказ-наряд не найден.")
	case errors.Is(err, errOrderHasTransactions):
		fail(w, http.StatusConflict, err.Error())
	case err != nil:
		internalError(w, err)
	default:
		respond(w, http.StatusOK, map[string]int64{"id": id})
	}
}

func (s *store) removeOrder(id int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var exists, linked, legacyStock bool
	err = tx.QueryRow(`SELECT EXISTS (SELECT 1 FROM orders WHERE id = ?1),
		EXISTS (SELECT 1 FROM payments WHERE order_id = ?1) OR EXISTS (SELECT 1 FROM payroll_payments WHERE order_id = ?1),
		EXISTS (SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'stock_moves')`, id).
		Scan(&exists, &linked, &legacyStock)
	if err != nil {
		return err
	}
	if !exists {
		return errOrderNotFound
	}
	if linked {
		return errOrderHasTransactions
	}
	if legacyStock {
		if err := tx.QueryRow("SELECT EXISTS (SELECT 1 FROM stock_moves WHERE order_id = ?)", id).Scan(&linked); err != nil {
			return err
		}
		if linked {
			return errOrderHasTransactions
		}
	}

	for _, statement := range []string{
		"DELETE FROM order_approvals WHERE order_id = ?",
		"DELETE FROM order_items WHERE order_id = ?",
		"DELETE FROM orders WHERE id = ?",
		"INSERT INTO deleted_order_ids(id) VALUES (?)",
	} {
		if _, err := tx.Exec(statement, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}
