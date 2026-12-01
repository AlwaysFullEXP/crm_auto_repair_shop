package main

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"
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
	ID        int64   `json:"id"`
	SKU       string  `json:"sku"`
	Name      string  `json:"name"`
	Available float64 `json:"available"`
	Unit      string  `json:"unit"`
	Price     int64   `json:"price"`
	Cost      *int64  `json:"cost"`
}

// Cancelled orders release their parts. Closed orders keep their quantities deducted.
const inventoryUsed = `COALESCE((SELECT SUM(i.quantity) FROM order_items i
	JOIN orders o ON o.id = i.order_id WHERE i.stock_id = inventory_parts.id AND o.status <> 'cancelled'), 0)`

var errStockUnavailable = errors.New("Недостаточно запчастей на складе или складская позиция не найдена.")
var errStockUnit = errors.New("Единица измерения позиции изменилась. Выберите запчасть со склада заново.")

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
		rows, err := s.db.Query(`SELECT inventory_parts.id, sku, name, inventory_parts.quantity - ` + inventoryUsed + `, unit, price, cost
			FROM inventory_parts WHERE archived = 0 ORDER BY name, sku`)
		if err != nil {
			internalError(w, err)
			return
		}
		defer rows.Close()
		parts := []inventoryPart{}
		for rows.Next() {
			var p inventoryPart
			var quantity int64
			if err := rows.Scan(&p.ID, &p.SKU, &p.Name, &quantity, &p.Unit, &p.Price, &p.Cost); err != nil {
				internalError(w, err)
				return
			}
			p.Available = float64(quantity) / float64(quantityScale(p.Unit))
			parts = append(parts, p)
		}
		if err := rows.Err(); err != nil {
			internalError(w, err)
			return
		}
		respond(w, 200, parts)
	case http.MethodPost, http.MethodPut:
		s.saveInventoryPart(w, r)
	case http.MethodDelete:
		s.archiveInventoryPart(w, r)
	default:
		w.Header().Set("Allow", "GET, POST, PUT, DELETE")
		fail(w, 405, "Метод не поддерживается.")
	}
}

func (s *store) saveInventoryPart(w http.ResponseWriter, r *http.Request) {
	var input struct {
		inventoryPart
		PreviousAvailable *float64 `json:"previousAvailable"`
		PreviousUnit      string   `json:"previousUnit"`
	}
	if decode(w, r, &input) != nil {
		fail(w, 400, "Проверьте данные запчасти.")
		return
	}
	input.SKU = strings.TrimSpace(input.SKU)
	input.Name = strings.TrimSpace(input.Name)
	create := r.Method == http.MethodPost
	if input.SKU == "" || len(input.SKU) > 120 || input.Name == "" || len(input.Name) > 600 ||
		input.Price < 0 || input.Price > 100000000 ||
		(input.Cost != nil && (*input.Cost < 0 || *input.Cost > 100000000)) ||
		(create && input.ID != 0) || (!create && input.ID < 1) {
		fail(w, 400, "Проверьте артикул, название, остаток и цены.")
		return
	}
	tx, err := s.db.Begin()
	if err != nil {
		internalError(w, err)
		return
	}
	defer tx.Rollback()
	currentUnit := unitPieces
	if !create {
		var usedInOrders bool
		err = tx.QueryRow(`SELECT unit, EXISTS(SELECT 1 FROM order_items WHERE stock_id = inventory_parts.id)
			FROM inventory_parts WHERE id = ? AND archived = 0`, input.ID).Scan(&currentUnit, &usedInOrders)
		if errors.Is(err, sql.ErrNoRows) {
			fail(w, 404, "Запчасть не найдена.")
			return
		}
		if err != nil {
			internalError(w, err)
			return
		}
		if input.PreviousUnit != "" && input.PreviousUnit != currentUnit {
			fail(w, 409, errStockUnit.Error())
			return
		}
		if input.Unit != "" && input.Unit != currentUnit && (usedInOrders || input.PreviousAvailable == nil) {
			fail(w, 409, "Единицу измерения можно заменить до добавления запчасти в заказ. Укажите остаток в новой единице.")
			return
		}
	}
	if input.Unit == "" {
		input.Unit = currentUnit
	}
	available, valid := storageQuantity(input.Available, input.Unit)
	if !valid {
		fail(w, 400, "Укажите целое количество штук или объём в литрах с точностью до миллилитра.")
		return
	}
	var previous *int64
	if input.PreviousAvailable != nil {
		quantity, valid := storageQuantity(*input.PreviousAvailable, currentUnit)
		if !valid {
			fail(w, 400, "Проверьте предыдущее значение остатка.")
			return
		}
		previous = &quantity
	}
	if create {
		err = tx.QueryRow(`INSERT INTO inventory_parts(sku, name, quantity, price, cost, unit)
			VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT(sku) DO NOTHING RETURNING id`,
			input.SKU, input.Name, available, input.Price, input.Cost, input.Unit).Scan(&input.ID)
	} else {
		err = tx.QueryRow(`UPDATE inventory_parts SET sku = ?, name = ?, price = ?, cost = ?, unit = ?,
			quantity = CASE WHEN ? IS NULL THEN inventory_parts.quantity ELSE ? + `+inventoryUsed+` END
			WHERE inventory_parts.id = ? AND (? IS NULL OR inventory_parts.quantity - `+inventoryUsed+` = ?)
			AND NOT EXISTS (SELECT 1 FROM inventory_parts other WHERE other.sku = ? AND other.id <> inventory_parts.id)
			RETURNING quantity - `+inventoryUsed,
			input.SKU, input.Name, input.Price, input.Cost, input.Unit, previous, available,
			input.ID, previous, previous, input.SKU).Scan(&available)
	}
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, 409, "Артикул уже используется или остаток изменился. Обновите данные склада.")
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
	input.Available = float64(available) / float64(quantityScale(input.Unit))
	if create {
		respond(w, 201, input.inventoryPart)
		return
	}
	respond(w, 200, input.inventoryPart)
}

func (s *store) archiveInventoryPart(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.URL.Query().Get("id"), 10, 64)
	if err != nil || id < 1 {
		fail(w, 400, "Выберите запчасть.")
		return
	}
	tx, err := s.db.Begin()
	if err != nil {
		internalError(w, err)
		return
	}
	defer tx.Rollback()
	err = tx.QueryRow("UPDATE inventory_parts SET archived = 1 WHERE id = ? RETURNING id", id).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, 404, "Запчасть не найдена.")
		return
	}
	if err == nil {
		_, err = tx.Exec("UPDATE order_items SET stock_id = NULL WHERE stock_id = ?", id)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		internalError(w, err)
		return
	}
	respond(w, 200, map[string]int64{"id": id})
}
