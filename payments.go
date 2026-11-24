package main

import (
	"database/sql"
	"errors"
	"net/http"
	"time"
)

type payment struct {
	ID      string `json:"id"`
	OrderID int64  `json:"orderId"`
	Amount  int64  `json:"amount"`
	PaidOn  string `json:"paidOn"`
}

type paymentReceipt struct {
	payment
	OrderStatus string `json:"orderStatus"`
}

// readyPaymentStatus applies to orders that are ready for settlement.
func readyPaymentStatus(total, paid int64) string {
	if paid > 0 && paid < total {
		return "partial"
	}
	return "ready"
}

func (s *store) payments(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		rows, err := s.db.Query("SELECT request_id, order_id, amount, paid_on FROM payments ORDER BY paid_on DESC, rowid DESC")
		if err != nil {
			internalError(w, err)
			return
		}
		defer rows.Close()
		payments := []payment{}
		for rows.Next() {
			var p payment
			if err := rows.Scan(&p.ID, &p.OrderID, &p.Amount, &p.PaidOn); err != nil {
				internalError(w, err)
				return
			}
			payments = append(payments, p)
		}
		if err := rows.Err(); err != nil {
			internalError(w, err)
			return
		}
		respond(w, http.StatusOK, payments)
	case http.MethodPost:
		s.createPayment(w, r)
	default:
		w.Header().Set("Allow", "GET, POST")
		fail(w, http.StatusMethodNotAllowed, "Метод не поддерживается.")
	}
}

func (s *store) createPayment(w http.ResponseWriter, r *http.Request) {
	var p payment
	if decode(w, r, &p) != nil || len(p.ID) == 0 || len(p.ID) > 64 ||
		p.OrderID < 1 || p.Amount < 1 || p.Amount > 100000000000000 {
		fail(w, http.StatusBadRequest, "Проверьте заказ и сумму оплаты.")
		return
	}
	paidOn, err := time.Parse("2006-01-02", p.PaidOn)
	if err != nil || paidOn.Year() < 1 || paidOn.Format("2006-01-02") != p.PaidOn {
		fail(w, http.StatusBadRequest, "Укажите дату оплаты.")
		return
	}

	tx, err := s.db.Begin()
	if err != nil {
		internalError(w, err)
		return
	}
	defer tx.Rollback()

	var existing payment
	existing.ID = p.ID
	err = tx.QueryRow("SELECT order_id, amount, paid_on FROM payments WHERE request_id = ?", p.ID).
		Scan(&existing.OrderID, &existing.Amount, &existing.PaidOn)
	if err == nil {
		if existing != p {
			fail(w, http.StatusConflict, "Этот платёж уже сохранён с другими данными.")
			return
		}
		var status string
		if err := tx.QueryRow("SELECT status FROM orders WHERE id = ?", p.OrderID).Scan(&status); err != nil {
			internalError(w, err)
			return
		}
		respond(w, http.StatusOK, paymentReceipt{existing, status})
		return
	}
	if !errors.Is(err, sql.ErrNoRows) {
		internalError(w, err)
		return
	}

	result, err := tx.Exec(`INSERT INTO payments(request_id, order_id, amount, paid_on)
		SELECT ?, id, ?, ? FROM orders WHERE id = ?`, p.ID, p.Amount, p.PaidOn, p.OrderID)
	if err != nil {
		internalError(w, err)
		return
	}
	count, err := result.RowsAffected()
	if err != nil {
		internalError(w, err)
		return
	}
	if count == 0 {
		fail(w, http.StatusNotFound, "Заказ-наряд не найден.")
		return
	}
	var status string
	var total int64
	if err := tx.QueryRow("SELECT status, total FROM orders WHERE id = ?", p.OrderID).Scan(&status, &total); err != nil {
		internalError(w, err)
		return
	}
	if status == "ready" || status == "partial" {
		paid, err := orderPaidAmount(tx, p.OrderID)
		if err != nil {
			internalError(w, err)
			return
		}
		status = readyPaymentStatus(total, paid)
		if _, err := tx.Exec("UPDATE orders SET status = ? WHERE id = ?", status, p.OrderID); err != nil {
			internalError(w, err)
			return
		}
	}
	if err := tx.Commit(); err != nil {
		internalError(w, err)
		return
	}
	respond(w, http.StatusCreated, paymentReceipt{p, status})
}
