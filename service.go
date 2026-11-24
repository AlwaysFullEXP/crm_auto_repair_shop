package main

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"time"
)

const serviceSchema = `
CREATE TABLE IF NOT EXISTS service_contacts (
 customer_id INTEGER PRIMARY KEY REFERENCES customers(id),
 contacted_on TEXT NOT NULL
);
`

func validServiceDay(value string) bool {
	day, err := time.Parse("2006-01-02", value)
	return err == nil && day.Year() > 0 && day.Format("2006-01-02") == value
}

func validateService(w http.ResponseWriter, o *order) bool {
	if o.Mileage != "" {
		mileage, err := strconv.ParseUint(o.Mileage, 10, 32)
		if err != nil || mileage > 99999999 || strconv.FormatUint(mileage, 10) != o.Mileage {
			fail(w, 400, "Укажите пробег целым числом километров.")
			return false
		}
	}
	if o.ServiceOn != "" && !validServiceDay(o.ServiceOn) {
		fail(w, 400, "Проверьте дату следующего ТО.")
		return false
	}
	return true
}

type serviceContact struct {
	CustomerID  int64  `json:"customerId"`
	ContactedOn string `json:"contactedOn"`
}

func (s *store) serviceContacts(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		rows, err := s.db.Query("SELECT customer_id, contacted_on FROM service_contacts ORDER BY customer_id")
		if err != nil {
			internalError(w, err)
			return
		}
		defer rows.Close()
		contacts := []serviceContact{}
		for rows.Next() {
			var contact serviceContact
			if err := rows.Scan(&contact.CustomerID, &contact.ContactedOn); err != nil {
				internalError(w, err)
				return
			}
			contacts = append(contacts, contact)
		}
		if err := rows.Err(); err != nil {
			internalError(w, err)
			return
		}
		respond(w, 200, contacts)
	case http.MethodPut:
		var contact serviceContact
		if decode(w, r, &contact) != nil || contact.CustomerID < 1 || !validServiceDay(contact.ContactedOn) {
			fail(w, 400, "Укажите клиента и дату контакта.")
			return
		}
		err := s.db.QueryRow(`INSERT INTO service_contacts(customer_id,contacted_on)
   SELECT id,? FROM customers WHERE id=?
   ON CONFLICT(customer_id) DO UPDATE SET contacted_on=max(service_contacts.contacted_on,excluded.contacted_on)
   RETURNING contacted_on`, contact.ContactedOn, contact.CustomerID).Scan(&contact.ContactedOn)
		if errors.Is(err, sql.ErrNoRows) {
			fail(w, 404, "Клиент не найден.")
			return
		}
		if err != nil {
			internalError(w, err)
			return
		}
		respond(w, 200, contact)
	default:
		w.Header().Set("Allow", "GET, PUT")
		fail(w, 405, "Метод не поддерживается.")
	}
}
