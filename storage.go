package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

type store struct {
	db *sql.DB
}

type customer struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Phone string `json:"phone"`
}

type employee struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

const schema = `
CREATE TABLE IF NOT EXISTS customers (
	id INTEGER PRIMARY KEY,
	name TEXT NOT NULL,
	phone TEXT NOT NULL DEFAULT '',
	identity_key TEXT NOT NULL UNIQUE
);
CREATE TABLE IF NOT EXISTS employees (
	id INTEGER PRIMARY KEY,
	name TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS parts (
	id INTEGER PRIMARY KEY,
	name TEXT NOT NULL UNIQUE COLLATE NOCASE
);
CREATE TABLE IF NOT EXISTS vehicles (
	id INTEGER PRIMARY KEY,
	customer_id INTEGER NOT NULL REFERENCES customers(id),
	car TEXT NOT NULL,
	car_make TEXT NOT NULL,
	car_model TEXT NOT NULL,
	plate TEXT NOT NULL,
	identity_key TEXT,
	UNIQUE (customer_id, identity_key)
);
CREATE TABLE IF NOT EXISTS orders (
	id INTEGER PRIMARY KEY,
	customer_id INTEGER NOT NULL REFERENCES customers(id),
	employee_id INTEGER REFERENCES employees(id),
	car TEXT NOT NULL,
	plate TEXT NOT NULL,
	status TEXT NOT NULL,
	total INTEGER NOT NULL,
	created_at DATETIME NOT NULL
);
CREATE INDEX IF NOT EXISTS orders_customer ON orders(customer_id, id);
CREATE TABLE IF NOT EXISTS order_items (
	order_id INTEGER NOT NULL REFERENCES orders(id),
	position INTEGER NOT NULL,
	part_id INTEGER REFERENCES parts(id),
	name TEXT NOT NULL,
	kind TEXT NOT NULL,
	quantity INTEGER NOT NULL,
	price INTEGER NOT NULL,
	PRIMARY KEY (order_id, position)
);
CREATE TABLE IF NOT EXISTS payments (
	request_id TEXT PRIMARY KEY NOT NULL,
	order_id INTEGER NOT NULL REFERENCES orders(id),
	amount INTEGER NOT NULL CHECK (amount > 0),
	paid_on TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS payment_adjustments (
 request_id TEXT PRIMARY KEY NOT NULL,
 payment_id TEXT NOT NULL REFERENCES payments(request_id),
 amount INTEGER NOT NULL CHECK (amount > 0),
 paid_on TEXT NOT NULL,
 kind TEXT NOT NULL CHECK (kind IN ('void','refund')),
 reason TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS payment_adjustments_payment ON payment_adjustments(payment_id);
CREATE TABLE IF NOT EXISTS payroll_rates (
	employee_id INTEGER NOT NULL REFERENCES employees(id),
	effective_month TEXT NOT NULL,
	rate INTEGER NOT NULL CHECK (rate BETWEEN 0 AND 10000),
	PRIMARY KEY (employee_id, effective_month)
);
CREATE TABLE IF NOT EXISTS payroll_payments (
	request_id TEXT PRIMARY KEY NOT NULL,
	employee_id INTEGER NOT NULL REFERENCES employees(id),
	payroll_month TEXT NOT NULL,
	kind TEXT NOT NULL CHECK (kind IN ('payment', 'advance')),
	paid_on TEXT NOT NULL,
	amount INTEGER NOT NULL CHECK (amount > 0)
);
CREATE INDEX IF NOT EXISTS payroll_payments_employee_month ON payroll_payments(employee_id, payroll_month);
CREATE TABLE IF NOT EXISTS migrations (name TEXT PRIMARY KEY);
`

func loadStore(path string) (*store, error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDONLY, 0600)
	if err != nil {
		return nil, err
	}
	if err := file.Close(); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite3", path+"?_foreign_keys=on&_busy_timeout=5000&_txlock=immediate")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	s := &store{db: db}
	if err = s.initializeSchema(); err == nil {
		err = s.importOrders(filepath.Join(dir, "orders.json"))
	}
	if err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *store) initializeSchema() error {
	_, err := s.db.Exec(schema + serviceSchema + approvalSchema + inventorySchema + payrollOperationsSchema)
	if err == nil {
		err = s.addVehicleFields()
	}
	if err == nil {
		err = s.migrate("order_closed_at", "ALTER TABLE orders ADD COLUMN closed_at DATETIME")
	}
	if err == nil {
		err = s.applyMigration("order_vehicles", backfillOrderVehicles)
	}
	if err == nil {
		err = s.migrate("order_partial_payment", `
			UPDATE orders SET status = 'partial'
			WHERE status = 'ready' AND id IN (
				SELECT order_id FROM payments GROUP BY order_id HAVING SUM(amount) < orders.total
			)
		`)
	}
	if err == nil {
		err = s.migrate("order_schedule", `ALTER TABLE orders ADD COLUMN visit_at TEXT NOT NULL DEFAULT '';ALTER TABLE orders ADD COLUMN promised_at TEXT NOT NULL DEFAULT '';`)
	}
	if err == nil {
		err = s.migrate("order_due", `ALTER TABLE orders ADD COLUMN due_on TEXT NOT NULL DEFAULT '';`)
	}
	if err == nil {
		err = s.migrate("item_cost", `ALTER TABLE order_items ADD COLUMN cost INTEGER;
		ALTER TABLE order_items ADD COLUMN cost_on TEXT NOT NULL DEFAULT '';`)
	}
	if err == nil {
		err = s.migrate("order_service", `ALTER TABLE orders ADD COLUMN mileage TEXT NOT NULL DEFAULT '';
		ALTER TABLE orders ADD COLUMN service_on TEXT NOT NULL DEFAULT '';`)
	}
	if err == nil {
		err = s.migrate("order_concern", "ALTER TABLE orders ADD COLUMN concern TEXT NOT NULL DEFAULT ''")
	}
	if err == nil {
		err = s.migrate("vehicle_vin", `ALTER TABLE vehicles ADD COLUMN vin TEXT NOT NULL DEFAULT '';
  CREATE UNIQUE INDEX vehicles_customer_vin ON vehicles(customer_id, vin) WHERE vin <> '';`)
	}
	if err == nil {
		err = s.migrate("order_recommendations", "ALTER TABLE orders ADD COLUMN recommendations TEXT NOT NULL DEFAULT ''")
	}
	if err == nil {
		err = s.migrate("order_inventory", `ALTER TABLE order_items ADD COLUMN stock_id INTEGER REFERENCES inventory_parts(id);
  CREATE INDEX order_items_stock ON order_items(stock_id) WHERE stock_id IS NOT NULL;`)
	}
	if err == nil {
		err = s.migrate("inventory_units", `ALTER TABLE inventory_parts ADD COLUMN unit TEXT NOT NULL DEFAULT 'pcs' CHECK (unit IN ('pcs', 'l'));
		ALTER TABLE order_items ADD COLUMN unit TEXT NOT NULL DEFAULT 'pcs' CHECK (unit IN ('pcs', 'l'));`)
	}
	if err == nil {
		err = s.migrate("order_booking", `ALTER TABLE orders ADD COLUMN visit_end_at TEXT NOT NULL DEFAULT '';
		ALTER TABLE orders ADD COLUMN work_post INTEGER NOT NULL DEFAULT 0 CHECK (work_post BETWEEN 0 AND 2);
		CREATE INDEX orders_booking ON orders(work_post, visit_at) WHERE work_post > 0 AND status <> 'cancelled';`)
	}
	if err == nil {
		err = s.migrate("order_recommendation_items", `ALTER TABLE orders ADD COLUMN recommendation_items TEXT;
		ALTER TABLE orders ADD COLUMN recommendations_version INTEGER NOT NULL DEFAULT 0;`)
	}
	if err == nil {
		err = s.migrate("inventory_archive", "ALTER TABLE inventory_parts ADD COLUMN archived INTEGER NOT NULL DEFAULT 0")
	}
	if err == nil {
		err = s.migrate("payroll_payment_history", `ALTER TABLE payroll_payments ADD COLUMN reason TEXT NOT NULL DEFAULT '';
		ALTER TABLE payroll_payments ADD COLUMN voided_at TEXT NOT NULL DEFAULT '';`)
	}
	if err == nil {
		err = s.migrate("payroll_payment_order", `ALTER TABLE payroll_payments ADD COLUMN order_id INTEGER REFERENCES orders(id);
	ALTER TABLE payroll_payments ADD COLUMN order_work TEXT NOT NULL DEFAULT '';`)
	}
	if err == nil {
		err = s.migrate("payroll_bonus_void", "ALTER TABLE payroll_operations ADD COLUMN voided_at TEXT NOT NULL DEFAULT ''")
	}
	if err == nil {
		err = s.migrate("order_item_employee", "ALTER TABLE order_items ADD COLUMN employee_id INTEGER REFERENCES employees(id)")
	}
	if err == nil {
		err = s.migrate("deleted_order_ids", "CREATE TABLE deleted_order_ids (id INTEGER PRIMARY KEY)")
	}
	if err == nil {
		err = s.migrate("work_splits", `ALTER TABLE order_items ADD COLUMN split TEXT;
 ALTER TABLE orders ADD COLUMN split_history TEXT NOT NULL DEFAULT '[]';`)
	}
	if err == nil {
		err = s.migrate("archived_vehicles", `ALTER TABLE vehicles ADD COLUMN archived INTEGER NOT NULL DEFAULT 0;
 DROP INDEX vehicles_customer_vin;
 CREATE UNIQUE INDEX vehicles_customer_vin ON vehicles(customer_id,vin) WHERE vin<>'' AND archived=0;`)
	}
	return err
}

func (s *store) addVehicleFields() error {
	return s.migrate("vehicle_fields", `
		ALTER TABLE orders ADD COLUMN car_make TEXT NOT NULL DEFAULT '';
		ALTER TABLE orders ADD COLUMN car_model TEXT NOT NULL DEFAULT '';
	`)
}

func (s *store) migrate(name, statement string) error {
	return s.applyMigration(name, func(tx *sql.Tx) error {
		_, err := tx.Exec(statement)
		return err
	})
}

func (s *store) applyMigration(name string, apply func(*sql.Tx) error) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var applied bool
	if err := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM migrations WHERE name = ?)", name).Scan(&applied); err != nil {
		return err
	}
	if applied {
		return nil
	}
	if err := apply(tx); err != nil {
		return err
	}
	if _, err := tx.Exec("INSERT INTO migrations(name) VALUES (?)", name); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *store) importOrders(path string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var imported int
	if err := tx.QueryRow("SELECT count(*) FROM migrations WHERE name = 'legacy_orders'").Scan(&imported); err != nil || imported != 0 {
		return err
	}
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	var orders []order
	if err == nil {
		if err := json.Unmarshal(data, &orders); err != nil {
			return err
		}
	}
	for _, previous := range orders {
		if err := saveOrder(tx, &previous); err != nil {
			return err
		}
	}
	if _, err := tx.Exec("INSERT INTO migrations VALUES ('legacy_orders')"); err != nil {
		return err
	}
	return tx.Commit()
}

func customerKey(name, phone string) string {
	key, _ := json.Marshal([]string{strings.ToLower(strings.Join(strings.Fields(name), " ")), strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, phone)})
	return string(key)
}

func findOrCreateCustomer(tx *sql.Tx, name, phone string) (customer, error) {
	key := customerKey(name, phone)
	_, err := tx.Exec("INSERT INTO customers(name, phone, identity_key) VALUES (?, ?, ?) ON CONFLICT(identity_key) DO NOTHING", name, phone, key)
	if err != nil {
		return customer{}, err
	}
	var c customer
	err = tx.QueryRow("SELECT id, name, phone FROM customers WHERE identity_key = ?", key).Scan(&c.ID, &c.Name, &c.Phone)
	return c, err
}

func saveOrder(tx *sql.Tx, o *order) error {
	if err := validateBooking(*o); err != nil {
		return err
	}
	if err := checkBooking(tx, *o); err != nil {
		return err
	}
	var c customer
	var err error
	if o.CustomerID == 0 {
		c, err = findOrCreateCustomer(tx, o.Customer, o.Phone)
	} else {
		err = tx.QueryRow("SELECT id, name, phone FROM customers WHERE id = ?", o.CustomerID).Scan(&c.ID, &c.Name, &c.Phone)
	}
	if err != nil {
		return err
	}
	o.CustomerID, o.Customer, o.Phone = c.ID, c.Name, c.Phone
	employeeID, err := orderEmployee(tx, o)
	if err != nil {
		return err
	}
	if err := assignVehicleWithVIN(tx, o); err != nil {
		return err
	}
	orderID := o.ID
	if orderID == 0 {
		if err := tx.QueryRow("SELECT max(COALESCE((SELECT max(id) FROM orders), 0), COALESCE((SELECT max(id) FROM deleted_order_ids), 0)) + 1").Scan(&orderID); err != nil {
			return err
		}
	}
	var recommendationJSON any
	if o.RecommendationItems != nil {
		encoded, err := json.Marshal(o.RecommendationItems)
		if err != nil {
			return err
		}
		recommendationJSON = string(encoded)
	}
	result, err := tx.Exec(`INSERT INTO orders(id, customer_id, employee_id, car, car_make, car_model, plate, status, total, created_at, vehicle_id, visit_at, visit_end_at, work_post, promised_at, due_on, mileage, service_on, concern, recommendations, recommendation_items, recommendations_version)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, orderID, c.ID, employeeID, o.Car, o.CarMake, o.CarModel, o.Plate, o.Status, o.Total, o.CreatedAt, o.VehicleID, o.VisitAt, o.VisitEndAt, o.WorkPost, o.PromisedAt, o.DueOn, o.Mileage, o.ServiceOn, o.Concern, o.Recommendations, recommendationJSON, o.RecommendationsVersion)
	if err != nil {
		return err
	}
	o.ID, err = result.LastInsertId()
	if err != nil {
		return err
	}
	if err := saveOrderItems(tx, o); err != nil {
		return err
	}
	return checkOrderStock(tx, o.ID)
}

func orderEmployee(tx *sql.Tx, o *order) (any, error) {
	if o.EmployeeID == 0 {
		return nil, nil
	}
	err := tx.QueryRow("SELECT name FROM employees WHERE id = ?", o.EmployeeID).Scan(&o.Employee)
	return o.EmployeeID, err
}

func saveOrderItems(tx *sql.Tx, o *order) error {
	for position := range o.Items {
		item := &o.Items[position]
		var partID, stockID, employeeID any
		item.Employee = ""
		if item.EmployeeID != 0 {
			if err := tx.QueryRow("SELECT name FROM employees WHERE id = ?", item.EmployeeID).Scan(&item.Employee); err != nil {
				return err
			}
			employeeID = item.EmployeeID
		}
		unit := itemUnit(item.Unit)
		quantity, validQuantity := storageQuantity(item.Quantity, unit)
		if !validQuantity {
			return errors.New("invalid stored order quantity")
		}
		if item.StockID != 0 {
			var stockUnit string
			err := tx.QueryRow("SELECT unit FROM inventory_parts WHERE id = ? AND archived = 0", item.StockID).Scan(&stockUnit)
			if errors.Is(err, sql.ErrNoRows) {
				return errStockUnavailable
			}
			if err != nil {
				return err
			}
			if stockUnit != unit {
				return errStockUnit
			}
			stockID = item.StockID
		}
		if item.Kind == "part" {
			if _, err := tx.Exec("INSERT INTO parts(name) VALUES (?) ON CONFLICT(name) DO NOTHING", item.Name); err != nil {
				return err
			}
			var id int64
			if err := tx.QueryRow("SELECT id FROM parts WHERE name = ?", item.Name).Scan(&id); err != nil {
				return err
			}
			partID = id
		}
		split, err := item.splitJSON(tx)
		if err != nil {
			return err
		}
		if _, err := tx.Exec("INSERT INTO order_items(order_id, position, part_id, name, kind, quantity, price, cost, cost_on, stock_id, unit, employee_id, split) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)", o.ID, position, partID, item.Name, item.Kind, quantity, item.Price, item.Cost, item.CostOn, stockID, unit, employeeID, split); err != nil {
			return err
		}
	}
	return nil
}

var errOrderNotFound = errors.New("order not found")

func orderPaidAmount(tx *sql.Tx, id int64) (int64, error) {
	var paid int64
	err := tx.QueryRow("SELECT COALESCE(SUM(p.amount - COALESCE((SELECT SUM(a.amount) FROM payment_adjustments a WHERE a.payment_id = p.request_id), 0)), 0) FROM payments p WHERE p.order_id = ?", id).Scan(&paid)
	return paid, err
}

func (s *store) replaceOrderDetails(o *order, scheduleValues ...*string) (order, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return order{}, err
	}
	defer tx.Rollback()

	var status string
	err = tx.QueryRow("SELECT status FROM orders WHERE id = ?", o.ID).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		return order{}, errOrderNotFound
	}
	if err != nil {
		return order{}, err
	}
	if status == "ready" || status == "partial" {
		paid, err := orderPaidAmount(tx, o.ID)
		if err != nil {
			return order{}, err
		}
		status = readyPaymentStatus(o.Total, paid)
	}

	employeeID, err := orderEmployee(tx, o)
	if err != nil {
		return order{}, err
	}
	if _, err := tx.Exec("UPDATE orders SET employee_id = ?, total = ?, status = ? WHERE id = ?", employeeID, o.Total, status, o.ID); err != nil {
		return order{}, err
	}
	if len(scheduleValues) >= 2 && (scheduleValues[0] != nil || scheduleValues[1] != nil) {
		booking := order{ID: o.ID, Status: status}
		if err := tx.QueryRow("SELECT COALESCE(?, visit_at), COALESCE(?, promised_at), visit_end_at, work_post FROM orders WHERE id = ?", scheduleValues[0], scheduleValues[1], o.ID).
			Scan(&booking.VisitAt, &booking.PromisedAt, &booking.VisitEndAt, &booking.WorkPost); err != nil {
			return order{}, err
		}
		if booking.VisitAt != "" && booking.PromisedAt != "" && booking.VisitAt > booking.PromisedAt {
			return order{}, errInvalidSchedule
		}
		if err := validateBooking(booking); err != nil {
			return order{}, err
		}
		if err := checkBooking(tx, booking); err != nil {
			return order{}, err
		}
	}
	for index, column := range []string{"visit_at", "promised_at", "due_on", "mileage", "service_on"} {
		if index < len(scheduleValues) && scheduleValues[index] != nil {
			if _, err := tx.Exec("UPDATE orders SET "+column+" = ? WHERE id = ?", *scheduleValues[index], o.ID); err != nil {
				return order{}, err
			}
		}
	}
	before, err := readOrders(tx, "WHERE o.id=?", o.ID)
	if err != nil {
		return order{}, err
	}
	if _, err := tx.Exec("DELETE FROM order_items WHERE order_id = ?", o.ID); err != nil {
		return order{}, err
	}
	if err := saveOrderItems(tx, o); err != nil {
		return order{}, err
	}
	previous := splitSnapshot(before[0])
	if !reflect.DeepEqual(previous, splitSnapshot(*o)) {
		history, err := json.Marshal(append(before[0].SplitHistory, splitRevision{Author: o.splitAuthor, At: time.Now().UTC(), Works: previous}))
		if err != nil {
			return order{}, err
		}
		if _, err = tx.Exec("UPDATE orders SET split_history=? WHERE id=?", string(history), o.ID); err != nil {
			return order{}, err
		}
	}
	if err := checkOrderStock(tx, o.ID); err != nil {
		return order{}, err
	}
	orders, err := readOrders(tx, "WHERE o.id = ?", o.ID)
	if err != nil {
		return order{}, err
	}
	if err := tx.Commit(); err != nil {
		return order{}, err
	}
	return orders[0], nil
}

func (s *store) readOrders(condition string, args ...any) ([]order, error) {
	return readOrders(s.db, condition, args...)
}

func readOrders(db interface {
	Query(string, ...any) (*sql.Rows, error)
}, condition string, args ...any) ([]order, error) {
	rows, err := db.Query(`SELECT o.id, c.id, c.name, c.phone, o.car, o.car_make, o.car_model, o.plate, o.status, o.total, o.created_at, o.closed_at, COALESCE(o.vehicle_id, 0),
		COALESCE(e.id, 0), COALESCE(e.name, ''), i.position, i.name, i.kind, i.quantity, i.price, i.cost, i.cost_on, o.visit_at, o.visit_end_at, o.work_post, o.promised_at, o.due_on, o.mileage, o.service_on, o.concern, o.recommendations, o.recommendation_items, o.recommendations_version, COALESCE(v.vin, ''), COALESCE(i.stock_id, 0), COALESCE(NULLIF(i.unit, 'pcs'), ''), a.approved_at, a.amount, a.snapshot, COALESCE(i.employee_id, 0), COALESCE(ie.name, ''), i.split, o.split_history, COALESCE(v.archived,0)
		FROM orders o JOIN customers c ON c.id = o.customer_id
		LEFT JOIN vehicles v ON v.id = o.vehicle_id
 LEFT JOIN employees e ON e.id = o.employee_id LEFT JOIN order_items i ON i.order_id = o.id
		LEFT JOIN employees ie ON ie.id = i.employee_id
		LEFT JOIN order_approvals a ON a.id = (SELECT max(oa.id) FROM order_approvals oa WHERE oa.order_id = o.id) `+
		condition+" ORDER BY o.id DESC, i.position", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	orders := []order{}
	snapshots := map[int64]string{}
	for rows.Next() {
		var o order
		var position, quantity, price sql.NullInt64
		var name, kind, costOn, recommendationJSON sql.NullString
		var cost *int64
		var split sql.NullString
		var history string
		var stockID, employeeID int64
		var employee string
		var unit string
		var approval storedApproval
		if err := rows.Scan(&o.ID, &o.CustomerID, &o.Customer, &o.Phone, &o.Car, &o.CarMake, &o.CarModel, &o.Plate, &o.Status, &o.Total, &o.CreatedAt, &o.ClosedAt, &o.VehicleID,
			&o.EmployeeID, &o.Employee, &position, &name, &kind, &quantity, &price, &cost, &costOn, &o.VisitAt, &o.VisitEndAt, &o.WorkPost, &o.PromisedAt, &o.DueOn, &o.Mileage, &o.ServiceOn, &o.Concern, &o.Recommendations, &recommendationJSON, &o.RecommendationsVersion, &o.VIN, &stockID, &unit, &approval.at, &approval.amount, &approval.snapshot, &employeeID, &employee, &split, &history, &o.VehicleArchived); err != nil {
			return nil, err
		}
		if len(orders) == 0 || orders[len(orders)-1].ID != o.ID {
			if err := json.Unmarshal([]byte(history), &o.SplitHistory); err != nil {
				return nil, err
			}
			o.Items = []lineItem{}
			if recommendationJSON.Valid {
				if err := json.Unmarshal([]byte(recommendationJSON.String), &o.RecommendationItems); err != nil {
					return nil, err
				}
			} else {
				o.RecommendationItems = legacyRecommendations(o.Recommendations)
			}
			if approval.at.Valid {
				o.Approval = &estimateApproval{At: approval.at.Time, Amount: approval.amount.Int64}
				snapshots[o.ID] = approval.snapshot.String
			}
			orders = append(orders, o)
		}
		if position.Valid {
			current := &orders[len(orders)-1]
			var allocation *workSplit
			if split.Valid {
				if err := json.Unmarshal([]byte(split.String), &allocation); err != nil {
					return nil, err
				}
			}
			current.Items = append(current.Items, lineItem{Split: allocation, EmployeeID: employeeID, Employee: employee, StockID: stockID, Cost: cost, CostOn: costOn.String, Name: name.String, Kind: kind.String, Quantity: float64(quantity.Int64) / float64(quantityScale(unit)), Unit: unit, Price: price.Int64})
		}
	}
	for i := range orders {
		if orders[i].Approval != nil {
			orders[i].Approval.Current = snapshots[orders[i].ID] == estimateSnapshot(orders[i])
		}
	}
	return orders, rows.Err()
}
