package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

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
	if _, err = db.Exec(schema); err == nil {
		err = s.addVehicleFields()
	}
	if err == nil {
		err = s.importOrders(filepath.Join(dir, "orders.json"))
	}
	if err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *store) addVehicleFields() error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var applied bool
	if err := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM migrations WHERE name = 'vehicle_fields')").Scan(&applied); err != nil {
		return err
	}
	if applied {
		return nil
	}
	if _, err := tx.Exec(`
		ALTER TABLE orders ADD COLUMN car_make TEXT NOT NULL DEFAULT '';
		ALTER TABLE orders ADD COLUMN car_model TEXT NOT NULL DEFAULT '';
		INSERT INTO migrations(name) VALUES ('vehicle_fields');
	`); err != nil {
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

func findOrCreateCustomer(tx *sql.Tx, name, phone string) (customer, error) {
	key, _ := json.Marshal([]string{strings.ToLower(strings.Join(strings.Fields(name), " ")), strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, phone)})
	_, err := tx.Exec("INSERT INTO customers(name, phone, identity_key) VALUES (?, ?, ?) ON CONFLICT(identity_key) DO NOTHING", name, phone, string(key))
	if err != nil {
		return customer{}, err
	}
	var c customer
	err = tx.QueryRow("SELECT id, name, phone FROM customers WHERE identity_key = ?", string(key)).Scan(&c.ID, &c.Name, &c.Phone)
	return c, err
}

func saveOrder(tx *sql.Tx, o *order) error {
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
	var orderID any
	if o.ID != 0 {
		orderID = o.ID
	}
	result, err := tx.Exec(`INSERT INTO orders(id, customer_id, employee_id, car, car_make, car_model, plate, status, total, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, orderID, c.ID, employeeID, o.Car, o.CarMake, o.CarModel, o.Plate, o.Status, o.Total, o.CreatedAt)
	if err != nil {
		return err
	}
	o.ID, err = result.LastInsertId()
	if err != nil {
		return err
	}
	return saveOrderItems(tx, o)
}

func orderEmployee(tx *sql.Tx, o *order) (any, error) {
	if o.EmployeeID == 0 {
		return nil, nil
	}
	err := tx.QueryRow("SELECT name FROM employees WHERE id = ?", o.EmployeeID).Scan(&o.Employee)
	return o.EmployeeID, err
}

func saveOrderItems(tx *sql.Tx, o *order) error {
	for position, item := range o.Items {
		var partID any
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
		if _, err := tx.Exec("INSERT INTO order_items VALUES (?, ?, ?, ?, ?, ?, ?)", o.ID, position, partID, item.Name, item.Kind, item.Quantity, item.Price); err != nil {
			return err
		}
	}
	return nil
}

var errOrderNotFound = errors.New("order not found")

func (s *store) replaceOrderDetails(o *order) (order, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return order{}, err
	}
	defer tx.Rollback()

	employeeID, err := orderEmployee(tx, o)
	if err != nil {
		return order{}, err
	}
	result, err := tx.Exec("UPDATE orders SET employee_id = ?, total = ? WHERE id = ?", employeeID, o.Total, o.ID)
	if err != nil {
		return order{}, err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return order{}, err
	}
	if count == 0 {
		return order{}, errOrderNotFound
	}
	if _, err := tx.Exec("DELETE FROM order_items WHERE order_id = ?", o.ID); err != nil {
		return order{}, err
	}
	if err := saveOrderItems(tx, o); err != nil {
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
	rows, err := db.Query(`SELECT o.id, c.id, c.name, c.phone, o.car, o.car_make, o.car_model, o.plate, o.status, o.total, o.created_at,
		COALESCE(e.id, 0), COALESCE(e.name, ''), i.position, i.name, i.kind, i.quantity, i.price
		FROM orders o JOIN customers c ON c.id = o.customer_id
		LEFT JOIN employees e ON e.id = o.employee_id LEFT JOIN order_items i ON i.order_id = o.id `+
		condition+" ORDER BY o.id DESC, i.position", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	orders := []order{}
	for rows.Next() {
		var o order
		var position, quantity, price sql.NullInt64
		var name, kind sql.NullString
		if err := rows.Scan(&o.ID, &o.CustomerID, &o.Customer, &o.Phone, &o.Car, &o.CarMake, &o.CarModel, &o.Plate, &o.Status, &o.Total, &o.CreatedAt,
			&o.EmployeeID, &o.Employee, &position, &name, &kind, &quantity, &price); err != nil {
			return nil, err
		}
		if len(orders) == 0 || orders[len(orders)-1].ID != o.ID {
			o.Items = []lineItem{}
			orders = append(orders, o)
		}
		if position.Valid {
			current := &orders[len(orders)-1]
			current.Items = append(current.Items, lineItem{Name: name.String, Kind: kind.String, Quantity: quantity.Int64, Price: price.Int64})
		}
	}
	return orders, rows.Err()
}
