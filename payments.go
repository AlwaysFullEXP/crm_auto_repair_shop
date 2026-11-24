package main

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"
)

type payment struct {
	OriginalID string `json:"originalId,omitempty"`
	Kind       string `json:"kind,omitempty"`
	Reason     string `json:"reason,omitempty"`
	ID         string `json:"id"`
	OrderID    int64  `json:"orderId"`
	Amount     int64  `json:"amount"`
	PaidOn     string `json:"paidOn"`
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
		rows, err := s.db.Query(`SELECT request_id, order_id, amount, paid_on, original_id, kind, reason FROM (SELECT request_id, order_id, amount, paid_on, '' AS original_id, '' AS kind, '' AS reason, rowid AS sequence, 0 AS adjustment FROM payments
 UNION ALL SELECT a.request_id, p.order_id, -a.amount, a.paid_on, a.payment_id, a.kind, a.reason, a.rowid, 1
 FROM payment_adjustments a JOIN payments p ON p.request_id = a.payment_id
  ) ORDER BY paid_on DESC, adjustment DESC, sequence DESC`)
		if err != nil {
			internalError(w, err)
			return
		}
		defer rows.Close()
		payments := []payment{}
		for rows.Next() {
			var p payment
			if err := rows.Scan(&p.ID, &p.OrderID, &p.Amount, &p.PaidOn, &p.OriginalID, &p.Kind, &p.Reason); err != nil {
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

	p.Reason = strings.TrimSpace(p.Reason)
	if p.OriginalID != "" {
		if len(p.OriginalID) > 64 || (p.Kind != "void" && p.Kind != "refund") || p.Reason == "" || len(p.Reason) > 1000 {
			fail(w, http.StatusBadRequest, "Укажите вид и причину корректировки.")
			return
		}
		p.Amount = -p.Amount
	} else if p.Kind != "" || p.Reason != "" {
		fail(w, http.StatusBadRequest, "Выберите исходный платёж.")
		return
	}
	var existing payment
	existing.ID = p.ID
	err = tx.QueryRow(`SELECT order_id, amount, paid_on, '', '', '' FROM payments WHERE request_id = ?
 UNION ALL SELECT p.order_id, -a.amount, a.paid_on, a.payment_id, a.kind, a.reason
 FROM payment_adjustments a JOIN payments p ON p.request_id = a.payment_id WHERE a.request_id = ?`, p.ID, p.ID).
		Scan(&existing.OrderID, &existing.Amount, &existing.PaidOn, &existing.OriginalID, &existing.Kind, &existing.Reason)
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

	if p.OriginalID != "" {
		var original, adjusted int64
		err := tx.QueryRow(`SELECT p.amount, COALESCE(SUM(a.amount), 0) FROM payments p
  LEFT JOIN payment_adjustments a ON a.payment_id = p.request_id
  WHERE p.request_id = ? AND p.order_id = ? GROUP BY p.request_id`, p.OriginalID, p.OrderID).Scan(&original, &adjusted)
		if errors.Is(err, sql.ErrNoRows) {
			fail(w, http.StatusNotFound, "Исходный платёж не найден в заказе.")
			return
		}
		if err != nil {
			internalError(w, err)
			return
		}
		if -p.Amount > original-adjusted || (p.Kind == "void" && (adjusted != 0 || -p.Amount != original)) {
			fail(w, http.StatusConflict, "Сумма корректировки превышает остаток или платёж уже корректировался.")
			return
		}
		if _, err := tx.Exec("INSERT INTO payment_adjustments(request_id, payment_id, amount, paid_on, kind, reason) VALUES (?, ?, ?, ?, ?, ?)", p.ID, p.OriginalID, -p.Amount, p.PaidOn, p.Kind, p.Reason); err != nil {
			internalError(w, err)
			return
		}
	} else {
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
