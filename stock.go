package main

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"
)

const stockSchema = `
CREATE TABLE IF NOT EXISTS stock_moves (
 request_id TEXT PRIMARY KEY NOT NULL,
 part_id INTEGER NOT NULL REFERENCES parts(id),
 order_id INTEGER REFERENCES orders(id),
 quantity INTEGER NOT NULL,
 created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
 CHECK ((order_id IS NULL AND quantity > 0) OR (order_id IS NOT NULL AND quantity < 0))
);
CREATE INDEX IF NOT EXISTS stock_moves_part ON stock_moves(part_id, order_id);
`

type stockPart struct {
	ID     int64         `json:"id"`
	Name   string        `json:"name"`
	OnHand int64         `json:"onHand"`
	Orders []stockDemand `json:"orders"`
}

type stockDemand struct {
	OrderID  int64 `json:"orderId"`
	Needed   int64 `json:"needed"`
	Reserved int64 `json:"reserved"`
}

func readStock(db interface {
	Query(string, ...any) (*sql.Rows, error)
}) ([]stockPart, error) {
	rows, err := db.Query(`
 WITH balances AS (
   SELECT part_id, SUM(quantity) AS quantity FROM stock_moves GROUP BY part_id
 ), issued AS (
   SELECT part_id, order_id, -SUM(quantity) AS quantity FROM stock_moves
   WHERE order_id IS NOT NULL GROUP BY part_id, order_id
 ), demands AS (
   SELECT i.part_id, i.order_id, SUM(i.quantity) - COALESCE(a.quantity,0) AS quantity
   FROM order_items i JOIN orders o ON o.id=i.order_id
   LEFT JOIN issued a ON a.part_id=i.part_id AND a.order_id=i.order_id
   WHERE i.kind='part' AND o.status NOT IN ('closed','cancelled')
   GROUP BY i.part_id,i.order_id HAVING SUM(i.quantity) > COALESCE(a.quantity,0)
 )
 SELECT p.id,p.name,COALESCE(b.quantity,0),COALESCE(d.order_id,0),COALESCE(d.quantity,0)
 FROM parts p LEFT JOIN balances b ON b.part_id=p.id LEFT JOIN demands d ON d.part_id=p.id
 ORDER BY p.name,p.id,d.order_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []stockPart{}
	var free int64
	for rows.Next() {
		var part stockPart
		var demand stockDemand
		if err := rows.Scan(&part.ID, &part.Name, &part.OnHand, &demand.OrderID, &demand.Needed); err != nil {
			return nil, err
		}
		if len(result) == 0 || result[len(result)-1].ID != part.ID {
			part.Orders = []stockDemand{}
			result = append(result, part)
			free = part.OnHand
		}
		if demand.OrderID != 0 {
			demand.Reserved = demand.Needed
			if free < demand.Reserved {
				demand.Reserved = free
			}
			free -= demand.Reserved
			current := &result[len(result)-1]
			current.Orders = append(current.Orders, demand)
		}
	}
	return result, rows.Err()
}

type stockMove struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	OrderID  int64  `json:"orderId"`
	Quantity int64  `json:"quantity"`
}

func (s *store) stock(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		parts, err := readStock(s.db)
		if err != nil {
			internalError(w, err)
			return
		}
		respond(w, http.StatusOK, parts)
	case http.MethodPost:
		s.moveStock(w, r)
	default:
		w.Header().Set("Allow", "GET, POST")
		fail(w, 405, "Метод не поддерживается.")
	}
}

func (s *store) moveStock(w http.ResponseWriter, r *http.Request) {
	var move stockMove
	if decode(w, r, &move) != nil {
		fail(w, 400, "Проверьте данные складской операции.")
		return
	}
	move.Name = strings.TrimSpace(move.Name)
	if move.ID == "" || len(move.ID) > 64 || move.Name == "" || len(move.Name) > 600 ||
		move.OrderID < 0 || move.Quantity < 1 || move.Quantity > 1000000 {
		fail(w, 400, "Проверьте название и количество запчастей.")
		return
	}
	tx, err := s.db.Begin()
	if err != nil {
		internalError(w, err)
		return
	}
	defer tx.Rollback()
	var existing stockMove
	existing.ID = move.ID
	err = tx.QueryRow(`SELECT p.name,COALESCE(m.order_id,0),abs(m.quantity) FROM stock_moves m
 JOIN parts p ON p.id=m.part_id WHERE m.request_id=?`, move.ID).Scan(&existing.Name, &existing.OrderID, &existing.Quantity)
	if err == nil {
		if existing != move {
			fail(w, 409, "Операция уже записана с другими данными.")
			return
		}
		respond(w, 200, existing)
		return
	}
	if !errors.Is(err, sql.ErrNoRows) {
		internalError(w, err)
		return
	}
	var orderID any
	quantity := move.Quantity
	if move.OrderID == 0 {
		if _, err = tx.Exec("INSERT INTO parts(name) VALUES (?) ON CONFLICT(name) DO NOTHING", move.Name); err != nil {
			internalError(w, err)
			return
		}
	} else {
		parts, err := readStock(tx)
		if err != nil {
			internalError(w, err)
			return
		}
		var reserved int64
		for _, part := range parts {
			if part.Name != move.Name {
				continue
			}
			for _, demand := range part.Orders {
				if demand.OrderID == move.OrderID {
					reserved = demand.Reserved
					break
				}
			}
			break
		}
		if reserved < quantity {
			fail(w, 409, "Для этого заказа недостаточно запчастей в резерве.")
			return
		}
		orderID = move.OrderID
		quantity = -quantity
	}
	if _, err = tx.Exec("INSERT INTO stock_moves(request_id,part_id,order_id,quantity) VALUES (?,(SELECT id FROM parts WHERE name=?),?,?)",
		move.ID, move.Name, orderID, quantity); err != nil {
		internalError(w, err)
		return
	}
	if err = tx.Commit(); err != nil {
		internalError(w, err)
		return
	}
	respond(w, 201, move)
}
