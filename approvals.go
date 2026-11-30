package main

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const approvalSchema = `
CREATE TABLE IF NOT EXISTS order_approvals (
 id INTEGER PRIMARY KEY,
 order_id INTEGER NOT NULL REFERENCES orders(id),
 approved_at DATETIME NOT NULL,
 amount INTEGER NOT NULL,
 snapshot TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS order_approvals_order ON order_approvals(order_id, id);
`

type estimateApproval struct {
	At      time.Time `json:"at"`
	Amount  int64     `json:"amount"`
	Current bool      `json:"current"`
}

type estimateItem struct {
	Name     string
	Kind     string
	Quantity float64
	Price    int64
	Unit     string `json:"unit,omitempty"`
}

func estimateSnapshot(order order) string {
	items := []estimateItem{}
	for _, item := range order.Items {
		if item.Kind != "expense" {
			items = append(items, estimateItem{item.Name, item.Kind, item.Quantity, item.Price, item.Unit})
		}
	}
	snapshot, _ := json.Marshal(items)
	return string(snapshot)
}

func (s *store) approveEstimate(w http.ResponseWriter, r *http.Request, id int64) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		fail(w, 405, "Метод не поддерживается.")
		return
	}
	var input struct {
		Items []estimateItem `json:"items"`
	}
	if decode(w, r, &input) != nil || len(input.Items) == 0 || len(input.Items) > 100 {
		fail(w, 400, "Укажите позиции согласованной сметы.")
		return
	}
	for i := range input.Items {
		if input.Items[i].Unit == unitPieces {
			input.Items[i].Unit = ""
		}
	}
	expected, _ := json.Marshal(input.Items)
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
	if current.Status == "closed" || current.Status == "cancelled" || estimateSnapshot(current) != string(expected) {
		fail(w, 409, "Смета изменилась или заказ завершён. Откройте актуальный заказ.")
		return
	}
	if current.Approval != nil && current.Approval.Current {
		respond(w, 200, current)
		return
	}
	approval := estimateApproval{At: time.Now().UTC(), Amount: current.Total, Current: true}
	_, err = tx.Exec("INSERT INTO order_approvals(order_id,approved_at,amount,snapshot) VALUES (?,?,?,?)", id, approval.At, approval.Amount, string(expected))
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		internalError(w, err)
		return
	}
	current.Approval = &approval
	respond(w, 201, current)
}

func approvalOrderID(path string) (int64, bool) {
	id, err := strconv.ParseInt(strings.TrimSuffix(strings.TrimPrefix(path, "/api/orders/"), "/approval"), 10, 64)
	return id, err == nil && id > 0
}

type storedApproval struct {
	at       sql.NullTime
	amount   sql.NullInt64
	snapshot sql.NullString
}
