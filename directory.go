package main

import (
	"database/sql"
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"
)

func internalError(w http.ResponseWriter, err error) {
	log.Print(err)
	fail(w, http.StatusInternalServerError, "Не удалось выполнить операцию.")
}

func (s *store) customers(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		rows, err := s.db.Query("SELECT id, name, phone FROM customers ORDER BY name, id")
		if err != nil {
			internalError(w, err)
			return
		}
		defer rows.Close()
		customers := []customer{}
		for rows.Next() {
			var c customer
			if err := rows.Scan(&c.ID, &c.Name, &c.Phone); err != nil {
				internalError(w, err)
				return
			}
			customers = append(customers, c)
		}
		if err := rows.Err(); err != nil {
			internalError(w, err)
			return
		}
		respond(w, http.StatusOK, customers)
	case http.MethodPost:
		var input customer
		if decode(w, r, &input) != nil {
			fail(w, http.StatusBadRequest, "Проверьте данные клиента.")
			return
		}
		input.Name, input.Phone = strings.TrimSpace(input.Name), strings.TrimSpace(input.Phone)
		if input.Name == "" || len(input.Name) > 600 || len(input.Phone) > 100 {
			fail(w, http.StatusBadRequest, "Укажите имя и проверьте номер телефона.")
			return
		}
		tx, err := s.db.Begin()
		if err != nil {
			internalError(w, err)
			return
		}
		defer tx.Rollback()
		c, err := findOrCreateCustomer(tx, input.Name, input.Phone)
		if err == nil {
			err = tx.Commit()
		}
		if err != nil {
			internalError(w, err)
			return
		}
		respond(w, http.StatusCreated, c)
	default:
		w.Header().Set("Allow", "GET, POST")
		fail(w, http.StatusMethodNotAllowed, "Метод не поддерживается.")
	}
}

func (s *store) customerHistory(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(strings.TrimPrefix(r.URL.Path, "/api/customers/"), 10, 64)
	if err != nil || id < 1 {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		fail(w, http.StatusMethodNotAllowed, "Метод не поддерживается.")
		return
	}
	var c customer
	err = s.db.QueryRow("SELECT id, name, phone FROM customers WHERE id = ?", id).Scan(&c.ID, &c.Name, &c.Phone)
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, http.StatusNotFound, "Клиент не найден.")
		return
	}
	if err != nil {
		internalError(w, err)
		return
	}
	orders, err := s.readOrders("WHERE o.customer_id = ?", id)
	if err != nil {
		internalError(w, err)
		return
	}
	respond(w, http.StatusOK, struct {
		customer
		Orders []order `json:"orders"`
	}{c, orders})
}

func (s *store) employees(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		rows, err := s.db.Query("SELECT id, name FROM employees ORDER BY name, id")
		if err != nil {
			internalError(w, err)
			return
		}
		defer rows.Close()
		employees := []employee{}
		for rows.Next() {
			var e employee
			if err := rows.Scan(&e.ID, &e.Name); err != nil {
				internalError(w, err)
				return
			}
			employees = append(employees, e)
		}
		if err := rows.Err(); err != nil {
			internalError(w, err)
			return
		}
		respond(w, http.StatusOK, employees)
	case http.MethodPost:
		var e employee
		if decode(w, r, &e) != nil {
			fail(w, http.StatusBadRequest, "Проверьте данные сотрудника.")
			return
		}
		e.Name = strings.TrimSpace(e.Name)
		if e.Name == "" || len(e.Name) > 600 {
			fail(w, http.StatusBadRequest, "Укажите имя сотрудника.")
			return
		}
		result, err := s.db.Exec("INSERT INTO employees(name) VALUES (?)", e.Name)
		if err == nil {
			e.ID, err = result.LastInsertId()
		}
		if err != nil {
			internalError(w, err)
			return
		}
		respond(w, http.StatusCreated, e)
	default:
		w.Header().Set("Allow", "GET, POST")
		fail(w, http.StatusMethodNotAllowed, "Метод не поддерживается.")
	}
}
