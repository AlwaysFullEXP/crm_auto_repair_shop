package main

import (
	"database/sql"
	"encoding/json"
	"strings"
)

func assignOrderVehicle(tx *sql.Tx, o *order) error {
	if o.VehicleID != 0 {
		return tx.QueryRow(`SELECT car, car_make, car_model, plate FROM vehicles
			WHERE id = ? AND customer_id = ?`, o.VehicleID, o.CustomerID).
			Scan(&o.Car, &o.CarMake, &o.CarModel, &o.Plate)
	}

	plate := strings.ToUpper(strings.Join(strings.Fields(o.Plate), ""))
	if plate == "" {
		result, err := tx.Exec(`INSERT INTO vehicles(customer_id, car, car_make, car_model, plate)
			VALUES (?, ?, ?, ?, ?)`, o.CustomerID, o.Car, o.CarMake, o.CarModel, o.Plate)
		if err != nil {
			return err
		}
		o.VehicleID, err = result.LastInsertId()
		return err
	}

	key, _ := json.Marshal([]string{plate, strings.ToLower(strings.Join(strings.Fields(o.Car), " "))})
	return tx.QueryRow(`INSERT INTO vehicles(customer_id, car, car_make, car_model, plate, identity_key)
		VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT(customer_id, identity_key) DO UPDATE SET
		car = excluded.car, plate = excluded.plate,
		car_make = COALESCE(NULLIF(excluded.car_make, ''), vehicles.car_make),
		car_model = COALESCE(NULLIF(excluded.car_model, ''), vehicles.car_model)
		RETURNING id`, o.CustomerID, o.Car, o.CarMake, o.CarModel, o.Plate, string(key)).Scan(&o.VehicleID)
}

func backfillOrderVehicles(tx *sql.Tx) error {
	if _, err := tx.Exec("ALTER TABLE orders ADD COLUMN vehicle_id INTEGER REFERENCES vehicles(id)"); err != nil {
		return err
	}
	rows, err := tx.Query("SELECT id, customer_id, car, car_make, car_model, plate FROM orders ORDER BY id")
	if err != nil {
		return err
	}
	defer rows.Close()
	var existing []order
	for rows.Next() {
		var o order
		if err := rows.Scan(&o.ID, &o.CustomerID, &o.Car, &o.CarMake, &o.CarModel, &o.Plate); err != nil {
			return err
		}
		existing = append(existing, o)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, o := range existing {
		if err := assignOrderVehicle(tx, &o); err != nil {
			return err
		}
		if _, err := tx.Exec("UPDATE orders SET vehicle_id = ? WHERE id = ?", o.VehicleID, o.ID); err != nil {
			return err
		}
	}
	return nil
}
