package main

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"
)

const inventorySchema = `
CREATE TABLE IF NOT EXISTS inventory_parts (
	id INTEGER PRIMARY KEY,
	sku TEXT NOT NULL UNIQUE COLLATE NOCASE,
	name TEXT NOT NULL,
	quantity INTEGER NOT NULL CHECK (quantity >= 0),
	price INTEGER NOT NULL CHECK (price >= 0),
	cost INTEGER CHECK (cost >= 0)
);
`

type inventoryPart struct {
	ID        int64  `json:"id"`
	SKU       string `json:"sku"`
	Name      string `json:"name"`
	Available int64  `json:"available"`
	Price     int64  `json:"price"`
	Cost      *int64 `json:"cost"`
}

// Cancelled orders release their parts. Closed orders keep their quantities deducted.
const inventoryUsed = `COALESCE((SELECT SUM(i.quantity) FROM order_items i
	JOIN orders o ON o.id = i.order_id WHERE i.stock_id = inventory_parts.id AND o.status <> 'cancelled'), 0)`

var errStockUnavailable = errors.New("Недостаточно запчастей на складе или складская позиция не найдена.")

func checkOrderStock(tx *sql.Tx, orderID int64) error {
	var insufficient bool
	err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM inventory_parts
		WHERE inventory_parts.id IN (SELECT stock_id FROM order_items WHERE order_id = ? AND stock_id IS NOT NULL)
		AND inventory_parts.quantity < `+inventoryUsed+`)`, orderID).Scan(&insufficient)
	if err == nil && insufficient {
		return errStockUnavailable
	}
	return err
}

func (s *store) inventory(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		rows, err := s.db.Query(`SELECT inventory_parts.id, sku, name, inventory_parts.quantity - ` + inventoryUsed + `, price, cost
			FROM inventory_parts ORDER BY name, sku`)
		if err != nil {
			internalError(w, err)
			return
		}
		defer rows.Close()
		parts := []inventoryPart{}
		for rows.Next() {
			var p inventoryPart
			if err := rows.Scan(&p.ID, &p.SKU, &p.Name, &p.Available, &p.Price, &p.Cost); err != nil {
				internalError(w, err)
				return
			}
			parts = append(parts, p)
		}
		if err := rows.Err(); err != nil {
			internalError(w, err)
			return
		}
		respond(w, 200, parts)
	case http.MethodPost, http.MethodPut:
		s.saveInventoryPart(w, r)
	default:
		w.Header().Set("Allow", "GET, POST, PUT")
		fail(w, 405, "Метод не поддерживается.")
	}
}

func (s *store) saveInventoryPart(w http.ResponseWriter, r *http.Request) {
	var input struct {
		inventoryPart
		PreviousAvailable *int64 `json:"previousAvailable"`
	}
	if decode(w, r, &input) != nil {
		fail(w, 400, "Проверьте данные запчасти.")
		return
	}
	input.SKU = strings.TrimSpace(input.SKU)
	input.Name = strings.TrimSpace(input.Name)
	create := r.Method == http.MethodPost
	if input.SKU == "" || len(input.SKU) > 120 || input.Name == "" || len(input.Name) > 600 ||
		input.Available < 0 || input.Available > 1000000000 || input.Price < 0 || input.Price > 100000000 ||
		(input.Cost != nil && (*input.Cost < 0 || *input.Cost > 100000000)) ||
		(create && input.ID != 0) || (!create && input.ID < 1) {
		fail(w, 400, "Проверьте артикул, название, остаток и цены.")
		return
	}
	var err error
	if create {
		err = s.db.QueryRow(`INSERT INTO inventory_parts(sku, name, quantity, price, cost)
			VALUES (?, ?, ?, ?, ?) ON CONFLICT(sku) DO NOTHING RETURNING id`,
			input.SKU, input.Name, input.Available, input.Price, input.Cost).Scan(&input.ID)
	} else {
		err = s.db.QueryRow(`UPDATE inventory_parts SET sku = ?, name = ?, price = ?, cost = ?,
			quantity = CASE WHEN ? IS NULL THEN inventory_parts.quantity ELSE ? + `+inventoryUsed+` END
			WHERE inventory_parts.id = ? AND (? IS NULL OR inventory_parts.quantity - `+inventoryUsed+` = ?)
			AND NOT EXISTS (SELECT 1 FROM inventory_parts other WHERE other.sku = ? AND other.id <> inventory_parts.id)
			RETURNING quantity - `+inventoryUsed,
			input.SKU, input.Name, input.Price, input.Cost, input.PreviousAvailable, input.Available,
			input.ID, input.PreviousAvailable, input.PreviousAvailable, input.SKU).Scan(&input.Available)
	}
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, 409, "Артикул уже используется или остаток изменился. Обновите данные склада.")
		return
	}
	if err != nil {
		internalError(w, err)
		return
	}
	if create {
		respond(w, 201, input.inventoryPart)
		return
	}
	respond(w, 200, input.inventoryPart)
}
