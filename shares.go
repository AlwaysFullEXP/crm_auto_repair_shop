package main

import (
	"database/sql"
	"encoding/json"
	"time"
)

type workSplit struct {
	Rate   int64       `json:"rate"`
	Shares []workShare `json:"shares"`
}
type workShare struct {
	EmployeeID int64  `json:"employeeId"`
	Employee   string `json:"employee,omitempty"`
	Percent    int64  `json:"percent"`
	Amount     int64  `json:"amount"`
}

func (s *workSplit) valid() bool {
	seen := map[int64]bool{}
	var sum int64
	for _, p := range s.Shares {
		if p.EmployeeID <= 0 || seen[p.EmployeeID] || p.Percent <= 0 || p.Percent > 10000 {
			return false
		}
		seen[p.EmployeeID] = true
		sum += p.Percent
	}
	return sum == 10000 && s.Rate >= 0 && s.Rate <= 10000
}
func (item *lineItem) splitJSON(tx *sql.Tx) (any, error) {
	if item.Split == nil {
		return nil, nil
	}
	pool := (item.Price*int64(item.Quantity)*item.Split.Rate + 5000) / 10000
	var cumulative, paid int64
	for i := range item.Split.Shares {
		p := &item.Split.Shares[i]
		if err := tx.QueryRow("SELECT name FROM employees WHERE id=?", p.EmployeeID).Scan(&p.Employee); err != nil {
			return nil, err
		}
		cumulative += p.Percent
		target := (pool*cumulative + 5000) / 10000
		p.Amount = target - paid
		paid = target
	}
	data, err := json.Marshal(item.Split)
	return string(data), err
}

type splitRevision struct {
	Author string      `json:"author,omitempty"`
	At     time.Time   `json:"at"`
	Works  []splitWork `json:"works"`
}
type splitWork struct {
	Name  string     `json:"name"`
	Split *workSplit `json:"split"`
}

func splitSnapshot(o order) []splitWork {
	var works []splitWork
	for _, item := range o.Items {
		if item.Split != nil {
			works = append(works, splitWork{item.Name, item.Split})
		}
	}
	return works
}
