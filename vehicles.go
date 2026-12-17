package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
)

func assignOrderVehicle(tx *sql.Tx, o *order) error {
	if o.VehicleID != 0 {
		return tx.QueryRow(`SELECT car, car_make, car_model, plate FROM vehicles
			WHERE id = ? AND customer_id = ? AND archived=0`, o.VehicleID, o.CustomerID).
			Scan(&o.Car, &o.CarMake, &o.CarModel, &o.Plate)
	}

	key := vehicleIdentityKey(o.Plate, o.Car)
	if key == "" {
		result, err := tx.Exec(`INSERT INTO vehicles(customer_id, car, car_make, car_model, plate)
			VALUES (?, ?, ?, ?, ?)`, o.CustomerID, o.Car, o.CarMake, o.CarModel, o.Plate)
		if err != nil {
			return err
		}
		o.VehicleID, err = result.LastInsertId()
		return err
	}

	return tx.QueryRow(`INSERT INTO vehicles(customer_id, car, car_make, car_model, plate, identity_key)
		VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT(customer_id, identity_key) DO UPDATE SET
		car = excluded.car, plate = excluded.plate,
		car_make = COALESCE(NULLIF(excluded.car_make, ''), vehicles.car_make),
		car_model = COALESCE(NULLIF(excluded.car_model, ''), vehicles.car_model)
		RETURNING id`, o.CustomerID, o.Car, o.CarMake, o.CarModel, o.Plate, key).Scan(&o.VehicleID)
}

func vehicleIdentityKey(plate, car string) string {
	plate = strings.ToUpper(strings.Join(strings.Fields(plate), ""))
	if plate == "" {
		return ""
	}
	key, _ := json.Marshal([]string{plate, strings.ToLower(strings.Join(strings.Fields(car), " "))})
	return string(key)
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

func normalizeVIN(value string) string {
	return strings.ToUpper(strings.TrimSpace(value))
}

func validateVIN(w http.ResponseWriter, vin string) bool {
	if vin != "" && !vinPattern.MatchString(vin) {
		fail(w, 400, "VIN должен содержать 17 латинских букв и цифр без I, O и Q.")
		return false
	}
	return true
}

var vinPattern = regexp.MustCompile(`^[A-HJ-NPR-Z0-9]{17}$`)

var (
	errInvalidVehicle  = errors.New("Укажите марку и модель автомобиля.")
	errVehicleConflict = errors.New("У клиента уже есть автомобиль с такой маркой, моделью и госномером.")
)

func updateOrderVehicle(tx *sql.Tx, o *order, car, make, model, plate *string) error {
	if car == nil && make == nil && model == nil && plate == nil {
		return nil
	}
	if o.VehicleID == 0 {
		return errInvalidVehicle
	}
	newCar, newMake, newModel, newPlate := o.Car, o.CarMake, o.CarModel, o.Plate
	if make != nil {
		newMake = strings.TrimSpace(*make)
	}
	if model != nil {
		newModel = strings.TrimSpace(*model)
	}
	if plate != nil {
		newPlate = strings.TrimSpace(*plate)
	}
	switch {
	case newMake != "" || newModel != "":
		if newMake == "" || newModel == "" || len(newMake) > 600 || len(newModel) > 600 {
			return errInvalidVehicle
		}
		newCar = newMake + " " + newModel
	case car != nil:
		newCar = strings.TrimSpace(*car)
		if newCar == "" || len(newCar) > 600 {
			return errInvalidVehicle
		}
	}
	if newCar == o.Car && newMake == o.CarMake && newModel == o.CarModel && newPlate == o.Plate {
		return nil
	}
	key := vehicleIdentityKey(newPlate, newCar)
	if key != "" {
		var duplicate bool
		err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM vehicles WHERE customer_id = ? AND identity_key = ? AND id <> ?)`,
			o.CustomerID, key, o.VehicleID).Scan(&duplicate)
		if err != nil {
			return err
		}
		if duplicate {
			return errVehicleConflict
		}
	}
	var keyArg any
	if key != "" {
		keyArg = key
	}
	if _, err := tx.Exec(`UPDATE vehicles SET car = ?, car_make = ?, car_model = ?, plate = ?, identity_key = CASE WHEN archived=0 THEN ? END WHERE id = ?`,
		newCar, newMake, newModel, newPlate, keyArg, o.VehicleID); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE orders SET car = ?, car_make = ?, car_model = ?, plate = ? WHERE vehicle_id = ?`,
		newCar, newMake, newModel, newPlate, o.VehicleID); err != nil {
		return err
	}
	o.Car, o.CarMake, o.CarModel, o.Plate = newCar, newMake, newModel, newPlate
	return nil
}

func assignVehicleWithVIN(tx *sql.Tx, o *order) error {
	if o.VehicleID == 0 && o.VIN != "" {
		err := tx.QueryRow("SELECT id FROM vehicles WHERE customer_id = ? AND archived=0 AND vin = ?", o.CustomerID, o.VIN).Scan(&o.VehicleID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
	}
	if o.VehicleID == 0 && o.VIN != "" {
		var reusedPlate bool
		err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM vehicles
			WHERE customer_id = ? AND identity_key = ? AND vin <> '' AND vin <> ?)`,
			o.CustomerID, vehicleIdentityKey(o.Plate, o.Car), o.VIN).Scan(&reusedPlate)
		if err != nil {
			return err
		}
		if reusedPlate {
			return tx.QueryRow(`INSERT INTO vehicles(customer_id, car, car_make, car_model, plate, vin)
				VALUES (?, ?, ?, ?, ?, ?) RETURNING id`, o.CustomerID, o.Car, o.CarMake, o.CarModel, o.Plate, o.VIN).Scan(&o.VehicleID)
		}
	}
	useSaved := o.VehicleID != 0
	if err := assignOrderVehicle(tx, o); err != nil {
		return err
	}
	if useSaved || o.VIN == "" {
		return tx.QueryRow("SELECT vin FROM vehicles WHERE id = ?", o.VehicleID).Scan(&o.VIN)
	}
	_, err := tx.Exec("UPDATE vehicles SET vin = ? WHERE id = ?", o.VIN, o.VehicleID)
	return err
}

func (s *store) archiveVehicle(w http.ResponseWriter, r *http.Request) {
	if r.Method != "DELETE" {
		fail(w, 405, "Метод не поддерживается.")
		return
	}
	id, err := strconv.ParseInt(strings.TrimPrefix(r.URL.Path, "/api/vehicles/"), 10, 64)
	var input struct {
		CustomerID int64 `json:"customerId"`
	}
	if err != nil || id < 1 || decode(w, r, &input) != nil || input.CustomerID < 1 {
		fail(w, 400, "Проверьте автомобиль и клиента.")
		return
	}
	err = s.db.QueryRow("UPDATE vehicles SET archived=1,identity_key=NULL WHERE id=? AND customer_id=? RETURNING id", id, input.CustomerID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, 404, "Автомобиль не найден.")
		return
	}
	if err != nil {
		internalError(w, err)
		return
	}
	respond(w, 200, map[string]bool{"vehicleArchived": true})
}
