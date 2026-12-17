package main

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"
)

const payrollMonthLayout = "2006-01"

var errPayrollOrder = errors.New("Выберите закрытый заказ-наряд с работами этого сотрудника.")

type payrollEntry struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	PaidOn   string `json:"paidOn"`
	Amount   int64  `json:"amount"`
	Reason   string `json:"reason,omitempty"`
	VoidedAt string `json:"voidedAt,omitempty"`
	OrderID  int64  `json:"orderId,omitempty"`
	Work     string `json:"work,omitempty"`
	Month    string `json:"month,omitempty"`
}

type payrollAccrual struct {
	Share      int64      `json:"share,omitempty"`
	OrderID    int64      `json:"orderId"`
	EmployeeID int64      `json:"-"`
	Day        string     `json:"day"`
	Rate       *int64     `json:"rate"`
	Work       int64      `json:"work"`
	Amount     int64      `json:"amount"`
	Items      []lineItem `json:"items,omitempty"`
}

const payrollWork = `(SELECT i.order_id,i.position,i.name,i.quantity,i.price,
 COALESCE(json_extract(j.value,'$.employeeId'),i.employee_id) AS employee_id,
 json_extract(i.split,'$.rate') AS pool_rate,json_extract(j.value,'$.percent') AS share,
 json_extract(j.value,'$.amount') AS earned
 FROM order_items i LEFT JOIN json_each(i.split,'$.shares') j WHERE i.kind='work')`

func readAccruals(db interface {
	Query(string, ...any) (*sql.Rows, error)
}, condition string, args ...any) ([]payrollAccrual, error) {
	rows, err := db.Query(`SELECT o.id, COALESCE(i.employee_id, o.employee_id), date(o.closed_at), COALESCE(i.pool_rate,r.rate), COALESCE(i.share,0),COALESCE(i.earned,0), i.name, i.quantity, i.price
		FROM orders o JOIN `+payrollWork+` i ON i.order_id = o.id
		LEFT JOIN payroll_rates r ON r.employee_id = COALESCE(i.employee_id, o.employee_id) AND r.effective_month = (
			SELECT max(effective_month) FROM payroll_rates
			WHERE employee_id = COALESCE(i.employee_id, o.employee_id) AND effective_month <= strftime('%Y-%m', o.closed_at)
		)
		WHERE o.status = 'closed' AND o.closed_at IS NOT NULL AND COALESCE(i.employee_id, o.employee_id) IS NOT NULL `+condition+
		` ORDER BY date(o.closed_at) DESC, o.id DESC, COALESCE(i.employee_id, o.employee_id), i.share IS NOT NULL, i.position`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []payrollAccrual{}
	for rows.Next() {
		var a payrollAccrual
		item := lineItem{Kind: "work"}
		if err := rows.Scan(&a.OrderID, &a.EmployeeID, &a.Day, &a.Rate, &a.Share, &a.Amount, &item.Name, &item.Quantity, &item.Price); err != nil {
			return nil, err
		}
		if a.Share != 0 || len(result) == 0 || result[len(result)-1].OrderID != a.OrderID || result[len(result)-1].EmployeeID != a.EmployeeID {
			result = append(result, a)
		}
		current := &result[len(result)-1]
		current.Items = append(current.Items, item)
		current.Work += int64(item.Quantity) * item.Price
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range result {
		a := &result[i]
		if a.Share == 0 && a.Rate != nil {
			a.Amount = (a.Work*(*a.Rate) + 5000) / 10000
		}
	}
	return result, nil
}

func (s *store) payrollAccruals(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		fail(w, http.StatusMethodNotAllowed, "Метод не поддерживается.")
		return
	}
	accruals, err := readAccruals(s.db, "")
	if err != nil {
		internalError(w, err)
		return
	}
	for i := range accruals {
		accruals[i].Items = nil
	}
	respond(w, http.StatusOK, accruals)
}

func (s *store) payroll(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodPut && r.Method != http.MethodPost && r.Method != http.MethodPatch && r.Method != http.MethodDelete {
		w.Header().Set("Allow", "GET, PUT, POST, PATCH, DELETE")
		fail(w, http.StatusMethodNotAllowed, "Метод не поддерживается.")
		return
	}
	id, err := strconv.ParseInt(r.URL.Query().Get("employeeId"), 10, 64)
	month := r.URL.Query().Get("month")
	if err != nil || id < 1 || ((r.Method != http.MethodGet || month != "") && !validDateValue(payrollMonthLayout, month)) {
		fail(w, http.StatusBadRequest, "Выберите сотрудника и расчётный месяц.")
		return
	}
	tx, err := s.db.Begin()
	if err != nil {
		internalError(w, err)
		return
	}
	defer tx.Rollback()
	var found int
	err = tx.QueryRow("SELECT 1 FROM employees WHERE id = ?", id).Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, http.StatusNotFound, "Сотрудник не найден.")
		return
	}
	if err != nil {
		internalError(w, err)
		return
	}

	switch r.Method {
	case http.MethodGet:
		s.readPayroll(w, tx, id, month)
	case http.MethodPut:
		var input struct {
			Rate *int64 `json:"rate"`
		}
		if decode(w, r, &input) != nil || input.Rate == nil || *input.Rate < 0 || *input.Rate > 10000 {
			fail(w, http.StatusBadRequest, "Укажите процент от 0 до 100.")
			return
		}
		_, err := tx.Exec(`INSERT INTO payroll_rates(employee_id, effective_month, rate) VALUES (?, ?, ?)
			ON CONFLICT(employee_id, effective_month) DO UPDATE SET rate = excluded.rate`, id, month, *input.Rate)
		if err == nil {
			err = tx.Commit()
		}
		if err != nil {
			internalError(w, err)
			return
		}
		respond(w, http.StatusOK, input)
	case http.MethodPost:
		s.recordPayrollPayment(w, r, tx, id, month)
	case http.MethodPatch:
		s.linkPayrollPayment(w, r, tx, id, month)
	case http.MethodDelete:
		s.voidPayrollPayment(w, r, tx, id, month)
	}
}

type payrollOpening struct {
	Balance           int64 `json:"openingBalance"`
	OpeningIncomplete bool  `json:"openingIncomplete"`
}

func readPayrollOpenings(tx *sql.Tx, employeeID int64, month string) (map[int64]payrollOpening, error) {
	result := map[int64]payrollOpening{}
	if month == "" {
		return result, nil
	}
	accruals, err := readAccruals(tx, `AND (? = 0 OR COALESCE(i.employee_id, o.employee_id) = ?)
		AND strftime('%Y-%m', o.closed_at) < ?`, employeeID, employeeID, month)
	if err != nil {
		return nil, err
	}
	for _, accrual := range accruals {
		opening := result[accrual.EmployeeID]
		opening.Balance += accrual.Amount
		opening.OpeningIncomplete = opening.OpeningIncomplete || accrual.Rate == nil
		result[accrual.EmployeeID] = opening
	}
	rows, err := tx.Query(`SELECT employee_id, SUM(change) FROM (
		SELECT employee_id, -amount AS change FROM payroll_payments
		WHERE payroll_month < ?1 AND voided_at = '' AND (?2 = 0 OR employee_id = ?2)
		UNION ALL
		SELECT employee_id, (`+payrollChange+`) - CASE WHEN kind = 'withholding' THEN amount ELSE 0 END
		FROM payroll_operations
		WHERE payroll_month < ?1 AND voided_at = '' AND (?2 = 0 OR employee_id = ?2)
	) GROUP BY employee_id`, month, employeeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, change int64
		if err := rows.Scan(&id, &change); err != nil {
			return nil, err
		}
		opening := result[id]
		opening.Balance += change
		result[id] = opening
	}
	return result, rows.Err()
}

func (s *store) readPayroll(w http.ResponseWriter, tx *sql.Tx, id int64, month string) {
	report := struct {
		payrollOpening
		Rate       *int64             `json:"rate"`
		Accruals   []payrollAccrual   `json:"accruals"`
		Payments   []payrollEntry     `json:"payments"`
		Operations []payrollOperation `json:"operations"`
		Loan       int64              `json:"loan"`
		Undated    int                `json:"undated"`
	}{Payments: []payrollEntry{}}
	openings, err := readPayrollOpenings(tx, id, month)
	if err != nil {
		internalError(w, err)
		return
	}
	report.payrollOpening = openings[id]
	err = tx.QueryRow(`SELECT rate FROM payroll_rates
		WHERE employee_id = ? AND effective_month <= ? ORDER BY effective_month DESC LIMIT 1`, id, month).Scan(&report.Rate)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		internalError(w, err)
		return
	}
	report.Accruals, err = readAccruals(tx, "AND COALESCE(i.employee_id, o.employee_id) = ? AND (? = '' OR strftime('%Y-%m', o.closed_at) = ?)", id, month, month)
	if err != nil {
		internalError(w, err)
		return
	}
	err = tx.QueryRow(`SELECT COUNT(DISTINCT o.id) FROM orders o JOIN `+payrollWork+` i ON i.order_id = o.id
		WHERE COALESCE(i.employee_id, o.employee_id) = ? AND o.status = 'closed' AND o.closed_at IS NULL`, id).Scan(&report.Undated)
	if err != nil {
		internalError(w, err)
		return
	}
	report.Operations, err = readPayrollOperations(tx, id, month)
	if err == nil {
		err = tx.QueryRow(`SELECT COALESCE(SUM(`+loanChange+`), 0) FROM payroll_operations WHERE employee_id = ?`, id).Scan(&report.Loan)
	}
	if err != nil {
		internalError(w, err)
		return
	}
	rows, err := tx.Query(`SELECT request_id, kind, paid_on, amount, reason, voided_at, COALESCE(order_id, 0), order_work, payroll_month FROM payroll_payments
		WHERE employee_id = ? AND (? = '' OR payroll_month = ?) ORDER BY paid_on DESC, rowid DESC`, id, month, month)
	if err != nil {
		internalError(w, err)
		return
	}
	defer rows.Close()
	for rows.Next() {
		var entry payrollEntry
		if err := rows.Scan(&entry.ID, &entry.Kind, &entry.PaidOn, &entry.Amount, &entry.Reason, &entry.VoidedAt, &entry.OrderID, &entry.Work, &entry.Month); err != nil {
			internalError(w, err)
			return
		}
		report.Payments = append(report.Payments, entry)
	}
	if err := rows.Err(); err != nil {
		internalError(w, err)
		return
	}
	respond(w, http.StatusOK, report)
}

func (s *store) recordPayrollPayment(w http.ResponseWriter, r *http.Request, tx *sql.Tx, id int64, month string) {
	var input payrollEntry
	if decode(w, r, &input) != nil || len(input.ID) == 0 || len(input.ID) > 64 ||
		len(input.Reason) > 1000 || input.VoidedAt != "" || input.Month != "" || input.Work != "" || input.OrderID < 0 || input.Amount < 1 || input.Amount > 100000000000000 ||
		(input.Kind != "payment" && input.Kind != "advance") || !validDateValue("2006-01-02", input.PaidOn) {
		fail(w, http.StatusBadRequest, "Проверьте тип, дату и сумму выплаты.")
		return
	}
	input.Reason = strings.TrimSpace(input.Reason)
	var existing payrollEntry
	var existingID int64
	var existingMonth string
	existing.ID = input.ID
	err := tx.QueryRow(`SELECT employee_id, payroll_month, kind, paid_on, amount, reason, voided_at, COALESCE(order_id, 0), order_work
		FROM payroll_payments WHERE request_id = ?`, input.ID).
		Scan(&existingID, &existingMonth, &existing.Kind, &existing.PaidOn, &existing.Amount, &existing.Reason, &existing.VoidedAt, &existing.OrderID, &existing.Work)
	if err == nil {
		input.Work = existing.Work
		if existing.VoidedAt != "" || existing != input || existingID != id || existingMonth != month {
			fail(w, http.StatusConflict, "Эта выплата уже сохранена с другими данными.")
			return
		}
		respond(w, http.StatusOK, existing)
		return
	}
	if !errors.Is(err, sql.ErrNoRows) {
		internalError(w, err)
		return
	}
	if input.OrderID != 0 {
		input.Work, err = payrollOrderWork(tx, id, input.OrderID)
		if errors.Is(err, errPayrollOrder) {
			fail(w, 400, err.Error())
			return
		}
		if err != nil {
			internalError(w, err)
			return
		}
	}
	_, err = tx.Exec(`INSERT INTO payroll_payments(request_id, employee_id, payroll_month, kind, paid_on, amount, reason, order_id, order_work)
		VALUES (?, ?, ?, ?, ?, ?, ?, NULLIF(?, 0), ?)`, input.ID, id, month, input.Kind, input.PaidOn, input.Amount, input.Reason, input.OrderID, input.Work)
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		internalError(w, err)
		return
	}
	respond(w, http.StatusCreated, input)
}

func payrollOrderWork(tx *sql.Tx, employeeID, orderID int64) (string, error) {
	var work sql.NullString
	err := tx.QueryRow(`SELECT group_concat(name, char(10)) FROM (
		SELECT i.name FROM orders o JOIN `+payrollWork+` i ON i.order_id = o.id
		WHERE o.id = ? AND COALESCE(i.employee_id, o.employee_id) = ? AND o.status = 'closed' ORDER BY i.position
	)`, orderID, employeeID).Scan(&work)
	if err == nil && !work.Valid {
		err = errPayrollOrder
	}
	return work.String, err
}

func (s *store) linkPayrollPayment(w http.ResponseWriter, r *http.Request, tx *sql.Tx, employeeID int64, month string) {
	entry := payrollEntry{ID: r.URL.Query().Get("paymentId"), Month: month}
	var input struct {
		OrderID int64 `json:"orderId"`
	}
	if entry.ID == "" || len(entry.ID) > 64 || decode(w, r, &input) != nil || input.OrderID < 1 {
		fail(w, 400, "Выберите выплату и заказ-наряд.")
		return
	}
	err := tx.QueryRow(`SELECT kind, paid_on, amount, reason, voided_at, COALESCE(order_id, 0), order_work
		FROM payroll_payments WHERE request_id = ? AND employee_id = ? AND payroll_month = ?`, entry.ID, employeeID, month).
		Scan(&entry.Kind, &entry.PaidOn, &entry.Amount, &entry.Reason, &entry.VoidedAt, &entry.OrderID, &entry.Work)
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, 404, "Выплата не найдена.")
		return
	}
	if err != nil {
		internalError(w, err)
		return
	}
	if entry.VoidedAt != "" || (entry.OrderID != 0 && entry.OrderID != input.OrderID) {
		fail(w, 409, "Выплата отменена или уже привязана к другому заказу.")
		return
	}
	if entry.OrderID == input.OrderID {
		respond(w, 200, entry)
		return
	}
	entry.Work, err = payrollOrderWork(tx, employeeID, input.OrderID)
	if errors.Is(err, errPayrollOrder) {
		fail(w, 400, err.Error())
		return
	}
	if err == nil {
		entry.OrderID = input.OrderID
		_, err = tx.Exec("UPDATE payroll_payments SET order_id = ?, order_work = ? WHERE request_id = ?", entry.OrderID, entry.Work, entry.ID)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		internalError(w, err)
		return
	}
	respond(w, 200, entry)
}

func (s *store) voidPayrollPayment(w http.ResponseWriter, r *http.Request, tx *sql.Tx, employeeID int64, month string) {
	id := r.URL.Query().Get("paymentId")
	if id == "" || len(id) > 64 {
		fail(w, 400, "Выберите выплату.")
		return
	}
	var entry payrollEntry
	entry.ID = id
	err := tx.QueryRow(`UPDATE payroll_payments SET voided_at = COALESCE(NULLIF(voided_at, ''), strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
		WHERE request_id = ? AND employee_id = ? AND payroll_month = ?
		RETURNING kind, paid_on, amount, reason, voided_at, COALESCE(order_id, 0), order_work`, id, employeeID, month).
		Scan(&entry.Kind, &entry.PaidOn, &entry.Amount, &entry.Reason, &entry.VoidedAt, &entry.OrderID, &entry.Work)
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, 404, "Выплата не найдена.")
		return
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		internalError(w, err)
		return
	}
	respond(w, 200, entry)
}

type payrollBalance struct {
	payrollOpening
	EmployeeID int64 `json:"employeeId"`
	Paid       int64 `json:"paid"`
	Earned     int64 `json:"earned"`
	Loan       int64 `json:"loan"`
	Withheld   int64 `json:"withheld"`
	Incomplete bool  `json:"incomplete"`
}

func (s *store) payrollBalances(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		fail(w, http.StatusMethodNotAllowed, "Метод не поддерживается.")
		return
	}
	month := r.URL.Query().Get("month")
	if month != "" && !validDateValue(payrollMonthLayout, month) {
		fail(w, 400, "Выберите расчётный месяц.")
		return
	}
	balances, err := s.readPayrollBalances(month)
	if err != nil {
		internalError(w, err)
		return
	}
	respond(w, http.StatusOK, balances)
}

func (s *store) readPayrollBalances(month string) ([]payrollBalance, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	openings, err := readPayrollOpenings(tx, 0, month)
	if err != nil {
		return nil, err
	}
	accruals, err := readAccruals(tx, "AND (? = '' OR strftime('%Y-%m', o.closed_at) = ?)", month, month)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(`SELECT e.id,
		COALESCE((SELECT SUM(amount) FROM payroll_payments WHERE employee_id = e.id AND voided_at = '' AND (?1 = '' OR payroll_month = ?1)), 0),
		EXISTS (SELECT 1 FROM orders o JOIN `+payrollWork+` i ON i.order_id = o.id
			WHERE COALESCE(i.employee_id, o.employee_id) = e.id AND o.status = 'closed' AND o.closed_at IS NULL),
  COALESCE((SELECT SUM(`+payrollChange+`) FROM payroll_operations WHERE employee_id = e.id AND voided_at = '' AND (?1 = '' OR payroll_month = ?1)), 0),
  COALESCE((SELECT SUM(`+loanChange+`) FROM payroll_operations WHERE employee_id = e.id), 0),
  COALESCE((SELECT SUM(amount) FROM payroll_operations WHERE employee_id = e.id AND kind = 'withholding' AND (?1 = '' OR payroll_month = ?1)), 0)
  FROM employees e ORDER BY e.name, e.id`, month)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []payrollBalance{}
	byEmployee := map[int64]int{}
	for rows.Next() {
		var b payrollBalance
		if err := rows.Scan(&b.EmployeeID, &b.Paid, &b.Incomplete, &b.Earned, &b.Loan, &b.Withheld); err != nil {
			return nil, err
		}
		b.payrollOpening = openings[b.EmployeeID]
		b.Incomplete = b.Incomplete || b.OpeningIncomplete
		byEmployee[b.EmployeeID] = len(result)
		result = append(result, b)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, accrual := range accruals {
		b := &result[byEmployee[accrual.EmployeeID]]
		b.Earned += accrual.Amount
		b.Incomplete = b.Incomplete || accrual.Rate == nil
	}
	return result, nil
}
