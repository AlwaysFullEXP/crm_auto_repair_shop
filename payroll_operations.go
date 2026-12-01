package main

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"
)

const payrollOperationsSchema = `
CREATE TABLE IF NOT EXISTS payroll_operations (
	request_id TEXT PRIMARY KEY NOT NULL,
	employee_id INTEGER NOT NULL REFERENCES employees(id),
	payroll_month TEXT NOT NULL,
	kind TEXT NOT NULL CHECK (kind IN ('bonus', 'fine', 'loan', 'repayment', 'withholding')),
	day TEXT NOT NULL,
	amount INTEGER NOT NULL CHECK (amount > 0),
	reason TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS payroll_operations_employee_day ON payroll_operations(employee_id, day);
`

type payrollOperation struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Day      string `json:"day"`
	Amount   int64  `json:"amount"`
	Reason   string `json:"reason"`
	Month    string `json:"month,omitempty"`
	VoidedAt string `json:"voidedAt,omitempty"`
}

const payrollChange = "CASE kind WHEN 'bonus' THEN amount WHEN 'fine' THEN -amount ELSE 0 END"
const loanChange = "CASE kind WHEN 'loan' THEN amount WHEN 'repayment' THEN -amount WHEN 'withholding' THEN -amount ELSE 0 END"

func (s *store) payrollOperations(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodDelete {
		s.voidPayrollBonus(w, r)
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST, DELETE")
		fail(w, 405, "Метод не поддерживается.")
		return
	}
	employeeID, err := strconv.ParseInt(r.URL.Query().Get("employeeId"), 10, 64)
	month := r.URL.Query().Get("month")
	var operation payrollOperation
	if err != nil || employeeID < 1 || !validDateValue(payrollMonthLayout, month) ||
		decode(w, r, &operation) != nil || len(operation.ID) == 0 || len(operation.ID) > 64 ||
		operation.Month != "" || operation.VoidedAt != "" || operation.Amount < 1 || operation.Amount > 100000000000000 || !validDateValue("2006-01-02", operation.Day) {
		fail(w, 400, "Проверьте сотрудника, месяц, дату и сумму операции.")
		return
	}
	switch operation.Kind {
	case "bonus", "fine", "loan", "repayment", "withholding":
	default:
		fail(w, 400, "Выберите вид операции.")
		return
	}
	operation.Reason = strings.TrimSpace(operation.Reason)
	if len(operation.Reason) > 4000 || (operation.Reason == "" && (operation.Kind == "bonus" || operation.Kind == "fine")) {
		fail(w, 400, "Укажите причину премии или штрафа.")
		return
	}

	tx, err := s.db.Begin()
	if err != nil {
		internalError(w, err)
		return
	}
	defer tx.Rollback()
	var employeeExists bool
	err = tx.QueryRow("SELECT EXISTS(SELECT 1 FROM employees WHERE id = ?)", employeeID).Scan(&employeeExists)
	if err != nil {
		internalError(w, err)
		return
	}
	if !employeeExists {
		fail(w, 404, "Сотрудник не найден.")
		return
	}

	existing := payrollOperation{ID: operation.ID}
	var existingEmployee int64
	var existingMonth string
	err = tx.QueryRow(`SELECT employee_id, payroll_month, kind, day, amount, reason, voided_at
		FROM payroll_operations WHERE request_id = ?`, operation.ID).
		Scan(&existingEmployee, &existingMonth, &existing.Kind, &existing.Day, &existing.Amount, &existing.Reason, &existing.VoidedAt)
	if err == nil {
		if existing != operation || existingEmployee != employeeID || existingMonth != month {
			fail(w, 409, "Операция уже сохранена с другими данными.")
			return
		}
		respond(w, 200, existing)
		return
	}
	if !errors.Is(err, sql.ErrNoRows) {
		internalError(w, err)
		return
	}
	if _, err = tx.Exec(`INSERT INTO payroll_operations(request_id, employee_id, payroll_month, kind, day, amount, reason)
		VALUES (?, ?, ?, ?, ?, ?, ?)`, operation.ID, employeeID, month, operation.Kind, operation.Day, operation.Amount, operation.Reason); err != nil {
		internalError(w, err)
		return
	}
	if operation.Kind == "repayment" || operation.Kind == "withholding" {
		var overpaid bool
		// Aggregate each date so the outcome does not depend on the order of entries on that day.
		err = tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM (
			SELECT SUM(SUM(`+loanChange+`)) OVER (ORDER BY day) AS balance
			FROM payroll_operations WHERE employee_id = ? GROUP BY day
		) WHERE balance < 0)`, employeeID).Scan(&overpaid)
		if err != nil {
			internalError(w, err)
			return
		}
		if overpaid {
			fail(w, 409, "Погашение превышает остаток долга. Проверьте сумму и дату.")
			return
		}
	}
	if err := tx.Commit(); err != nil {
		internalError(w, err)
		return
	}
	respond(w, 201, operation)
}

func (s *store) voidPayrollBonus(w http.ResponseWriter, r *http.Request) {
	employeeID, err := strconv.ParseInt(r.URL.Query().Get("employeeId"), 10, 64)
	month := r.URL.Query().Get("month")
	id := r.URL.Query().Get("operationId")
	if err != nil || employeeID < 1 || !validDateValue(payrollMonthLayout, month) || id == "" || len(id) > 64 {
		fail(w, 400, "Выберите премию.")
		return
	}
	tx, err := s.db.Begin()
	if err != nil {
		internalError(w, err)
		return
	}
	defer tx.Rollback()
	operation := payrollOperation{ID: id, Month: month, Kind: "bonus"}
	err = tx.QueryRow(`UPDATE payroll_operations
		SET voided_at = COALESCE(NULLIF(voided_at, ''), strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
		WHERE request_id = ? AND employee_id = ? AND payroll_month = ? AND kind = 'bonus'
		RETURNING day, amount, reason, voided_at`, id, employeeID, month).
		Scan(&operation.Day, &operation.Amount, &operation.Reason, &operation.VoidedAt)
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, 404, "Премия не найдена.")
		return
	}
	if err != nil {
		internalError(w, err)
		return
	}
	if err := tx.Commit(); err != nil {
		internalError(w, err)
		return
	}
	respond(w, 200, operation)
}

func readPayrollOperations(tx *sql.Tx, employeeID int64, month string) ([]payrollOperation, error) {
	rows, err := tx.Query(`SELECT request_id, kind, day, amount, reason, payroll_month, voided_at FROM payroll_operations
		WHERE employee_id = ? AND (? = '' OR payroll_month = ?) ORDER BY day DESC, rowid DESC`, employeeID, month, month)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	operations := []payrollOperation{}
	for rows.Next() {
		var operation payrollOperation
		if err := rows.Scan(&operation.ID, &operation.Kind, &operation.Day, &operation.Amount, &operation.Reason, &operation.Month, &operation.VoidedAt); err != nil {
			return nil, err
		}
		operations = append(operations, operation)
	}
	return operations, rows.Err()
}

func (s *store) payrollAdjustments(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		fail(w, 405, "Метод не поддерживается.")
		return
	}
	rows, err := s.db.Query(`SELECT day, SUM(` + payrollChange + `)
		FROM payroll_operations WHERE kind IN ('bonus', 'fine') AND voided_at = '' GROUP BY day ORDER BY day DESC`)
	if err != nil {
		internalError(w, err)
		return
	}
	defer rows.Close()
	type adjustment struct {
		Day    string `json:"day"`
		Amount int64  `json:"amount"`
	}
	adjustments := []adjustment{}
	for rows.Next() {
		var entry adjustment
		if err := rows.Scan(&entry.Day, &entry.Amount); err != nil {
			internalError(w, err)
			return
		}
		adjustments = append(adjustments, entry)
	}
	if err := rows.Err(); err != nil {
		internalError(w, err)
		return
	}
	respond(w, 200, adjustments)
}
