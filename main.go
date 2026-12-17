package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log"
	"mime"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

type lineItem struct {
	Split      *workSplit `json:"split,omitempty"`
	EmployeeID int64      `json:"employeeId,omitempty"`
	Employee   string     `json:"employee,omitempty"`
	StockID    int64      `json:"stockId,omitempty"`
	Cost       *int64     `json:"cost"`
	CostOn     string     `json:"costOn"`
	Name       string     `json:"name"`
	Kind       string     `json:"kind"`
	Quantity   float64    `json:"quantity"`
	Unit       string     `json:"unit,omitempty"`
	Price      int64      `json:"price"`
}

type order struct {
	splitAuthor            string
	VehicleArchived        bool                 `json:"vehicleArchived,omitempty"`
	SplitHistory           []splitRevision      `json:"splitHistory,omitempty"`
	VIN                    string               `json:"vin"`
	Recommendations        string               `json:"recommendations"`
	RecommendationItems    []recommendationItem `json:"recommendationItems"`
	RecommendationsVersion int64                `json:"recommendationsVersion"`
	Approval               *estimateApproval    `json:"approval"`
	Concern                string               `json:"concern"`
	Mileage                string               `json:"mileage"`
	ServiceOn              string               `json:"serviceOn"`
	DueOn                  string               `json:"dueOn"`

	VisitAt    string `json:"visitAt"`
	VisitEndAt string `json:"visitEndAt"`
	WorkPost   int    `json:"workPost"`
	PromisedAt string `json:"promisedAt"`

	VehicleID  int64      `json:"vehicleId"`
	CustomerID int64      `json:"customerId"`
	EmployeeID int64      `json:"employeeId"`
	Employee   string     `json:"employee"`
	ID         int64      `json:"id"`
	Customer   string     `json:"customer"`
	Phone      string     `json:"phone"`
	Car        string     `json:"car"`
	CarMake    string     `json:"carMake"`
	CarModel   string     `json:"carModel"`
	Plate      string     `json:"plate"`
	Status     string     `json:"status"`
	Items      []lineItem `json:"items"`
	Total      int64      `json:"total"`
	CreatedAt  time.Time  `json:"createdAt"`
	ClosedAt   *time.Time `json:"closedAt"`
}

var statuses = map[string]bool{"new": true, "active": true, "ready": true, "partial": true, "closed": true, "cancelled": true}

func respond(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(data)
}

func fail(w http.ResponseWriter, status int, message string) {
	respond(w, status, map[string]string{"error": message})
}

func decode(w http.ResponseWriter, r *http.Request, data any) error {
	contentType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || contentType != "application/json" {
		return errors.New("expected application/json")
	}
	r.Body = http.MaxBytesReader(w, r.Body, 128<<10)
	decoder := json.NewDecoder(r.Body)
	if err := decoder.Decode(data); err != nil {
		return err
	}
	if decoder.Decode(new(any)) != io.EOF {
		return errors.New("expected one JSON value")
	}
	return nil
}

func (s *store) list(w http.ResponseWriter, _ *http.Request) {
	orders, err := s.readOrders("")
	if err != nil {
		internalError(w, err)
		return
	}
	respond(w, http.StatusOK, orders)
}

func (s *store) create(w http.ResponseWriter, r *http.Request) {
	var next order
	if decode(w, r, &next) != nil {
		fail(w, http.StatusBadRequest, "Проверьте данные заказ-наряда.")
		return
	}

	next.Customer = strings.TrimSpace(next.Customer)
	next.Car = strings.TrimSpace(next.Car)
	next.CarMake = strings.TrimSpace(next.CarMake)
	next.CarModel = strings.TrimSpace(next.CarModel)
	if next.VehicleID == 0 && (next.CarMake != "" || next.CarModel != "") {
		if next.CarMake == "" || next.CarModel == "" || len(next.CarMake) > 600 || len(next.CarModel) > 600 {
			fail(w, http.StatusBadRequest, "Укажите марку и модель автомобиля.")
			return
		}
		next.Car = next.CarMake + " " + next.CarModel
	}
	next.Phone = strings.TrimSpace(next.Phone)
	next.Concern = strings.TrimSpace(next.Concern)
	if len(next.Concern) > 4000 {
		fail(w, 400, "Сократите описание обращения.")
		return
	}
	if next.Items == nil {
		next.Items = []lineItem{}
	}
	if (next.CustomerID == 0 && next.Customer == "") || (next.VehicleID == 0 && next.Car == "") {
		fail(w, http.StatusBadRequest, "Укажите клиента и автомобиль.")
		return
	}

	next.VIN = normalizeVIN(next.VIN)
	if !validateVIN(w, next.VIN) {
		return
	}
	if next.RecommendationItems == nil {
		next.RecommendationItems = legacyRecommendations(next.Recommendations)
	}
	if err := setRecommendations(&next, next.RecommendationItems); err != nil {
		fail(w, 400, err.Error())
		return
	}
	next.RecommendationsVersion = 0
	if !validateService(w, &next) || !validateDue(w, &next) || !validateSchedule(w, &next) || !validateOrderItems(w, &next) {
		return
	}

	next.VehicleArchived, next.SplitHistory = false, nil
	next.ID, next.Status, next.CreatedAt = 0, "new", time.Now().UTC()
	next.Employee, next.ClosedAt, next.Approval = "", nil, nil
	tx, err := s.db.Begin()
	if err != nil {
		internalError(w, err)
		return
	}
	defer tx.Rollback()
	err = saveOrder(tx, &next)
	if errors.Is(err, errInvalidBooking) {
		fail(w, 400, err.Error())
		return
	}
	if errors.Is(err, errStockUnavailable) || errors.Is(err, errStockUnit) || errors.Is(err, errPostOccupied) {
		fail(w, 409, err.Error())
		return
	}
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, http.StatusBadRequest, "Клиент, автомобиль или сотрудник не найден.")
		return
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		internalError(w, err)
		return
	}
	respond(w, http.StatusCreated, next)
}

func validateOrderItems(w http.ResponseWriter, o *order) bool {
	if len(o.Items) > 100 {
		fail(w, http.StatusBadRequest, "Укажите не более 100 позиций.")
		return false
	}
	o.Total = 0
	for i := range o.Items {
		item := &o.Items[i]
		item.Name = strings.TrimSpace(item.Name)
		unit := itemUnit(item.Unit)
		quantity, validQuantity := storageQuantity(item.Quantity, unit)
		if item.Split != nil && (item.Kind != "work" || item.EmployeeID != 0 || !item.Split.valid()) {
			fail(w, 400, "Выберите разных исполнителей и распределите ровно 100% фонда.")
			return false
		}
		if item.EmployeeID < 0 || (item.EmployeeID != 0 && item.Kind != "work") {
			fail(w, http.StatusBadRequest, "Исполнителя можно назначить только на работу.")
			return false
		}
		if item.Name == "" || len(item.Name) > 600 || (item.Kind != "work" && item.Kind != "part" && item.Kind != "expense") ||
			(item.StockID < 0 || (item.StockID != 0 && item.Kind != "part")) ||
			!validQuantity || quantity < 1 || item.Quantity > 10000 || (unit == unitLiters && item.Kind != "part") ||
			item.Price < 0 || item.Price > 100000000 {
			fail(w, http.StatusBadRequest, "Проверьте название, тип, количество и цену каждой позиции.")
			return false
		}
		costDate, costDateErr := time.Parse("2006-01-02", item.CostOn)
		if (item.Cost != nil && (*item.Cost < 0 || *item.Cost > 100000000 || item.Kind == "work")) ||
			(item.CostOn != "" && (item.Cost == nil || costDateErr != nil || costDate.Year() < 1 || costDate.Format("2006-01-02") != item.CostOn)) ||
			(item.Kind == "expense" && (item.Price != 0 || item.Cost == nil)) {
			fail(w, http.StatusBadRequest, "Проверьте себестоимость и дату расхода.")
			return false
		}
		scale := quantityScale(unit)
		if item.Unit == unitPieces {
			item.Unit = ""
		}
		o.Total += (item.Price*quantity + scale/2) / scale
	}
	return true
}

func (s *store) updateOrder(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(strings.TrimPrefix(r.URL.Path, "/api/orders/"), 10, 64)
	var input struct {
		SplitAuthor string     `json:"splitAuthor"`
		Mileage     *string    `json:"mileage"`
		ServiceOn   *string    `json:"serviceOn"`
		VisitAt     *string    `json:"visitAt"`
		PromisedAt  *string    `json:"promisedAt"`
		DueOn       *string    `json:"dueOn"`
		EmployeeID  *int64     `json:"employeeId"`
		Items       []lineItem `json:"items"`
	}
	if err != nil || id < 1 || decode(w, r, &input) != nil || input.Items == nil || input.EmployeeID == nil || *input.EmployeeID < 0 {
		fail(w, http.StatusBadRequest, "Проверьте данные заказ-наряда.")
		return
	}
	if len(input.SplitAuthor) > 600 {
		fail(w, 400, "Сократите имя автора.")
		return
	}
	next := order{splitAuthor: strings.TrimSpace(input.SplitAuthor), ID: id, EmployeeID: *input.EmployeeID, Items: input.Items}
	if !validateOrderItems(w, &next) {
		return
	}

	if input.VisitAt != nil {
		next.VisitAt = *input.VisitAt
	}
	if input.PromisedAt != nil {
		next.PromisedAt = *input.PromisedAt
	}
	if !validateSchedule(w, &next) {
		return
	}
	if input.Mileage != nil {
		next.Mileage = *input.Mileage
	}
	if input.ServiceOn != nil {
		next.ServiceOn = *input.ServiceOn
	}
	if input.DueOn != nil {
		next.DueOn = *input.DueOn
	}
	if !validateService(w, &next) || !validateDue(w, &next) {
		return
	}
	updated, err := s.replaceOrderDetails(&next, input.VisitAt, input.PromisedAt, input.DueOn, input.Mileage, input.ServiceOn)
	switch {
	case errors.Is(err, errInvalidSchedule), errors.Is(err, errInvalidBooking):
		fail(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, errOrderNotFound):
		fail(w, http.StatusNotFound, "Заказ-наряд не найден.")
	case errors.Is(err, sql.ErrNoRows):
		fail(w, http.StatusBadRequest, "Сотрудник не найден.")
	case errors.Is(err, errStockUnavailable), errors.Is(err, errStockUnit), errors.Is(err, errPostOccupied):
		fail(w, 409, err.Error())
	case err != nil:
		internalError(w, err)
	default:
		respond(w, http.StatusOK, updated)
	}
}

func (s *store) updateStatus(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(strings.TrimPrefix(r.URL.Path, "/api/orders/"))
	var update struct {
		Status        string `json:"status"`
		CloseOnCredit bool   `json:"closeOnCredit"`
	}
	if err != nil || decode(w, r, &update) != nil || !statuses[update.Status] {
		fail(w, http.StatusBadRequest, "Проверьте номер и статус заказ-наряда.")
		return
	}
	tx, err := s.db.Begin()
	if err != nil {
		internalError(w, err)
		return
	}
	defer tx.Rollback()
	current := order{ID: int64(id)}
	var total int64
	err = tx.QueryRow("SELECT status, total, visit_at, visit_end_at, work_post FROM orders WHERE id = ?", id).
		Scan(&current.Status, &total, &current.VisitAt, &current.VisitEndAt, &current.WorkPost)
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, http.StatusNotFound, "Заказ-наряд не найден.")
		return
	}
	if err != nil {
		internalError(w, err)
		return
	}
	if update.Status == "ready" || update.Status == "partial" || (update.Status == "closed" && current.Status != "closed" && !update.CloseOnCredit) {
		paid, err := orderPaidAmount(tx, int64(id))
		if err != nil {
			internalError(w, err)
			return
		}
		if update.Status == "closed" && paid < total {
			fail(w, http.StatusConflict, "Закрыть заказ можно только после полной оплаты.")
			return
		}
		if update.Status == "partial" && readyPaymentStatus(total, paid) != "partial" {
			fail(w, http.StatusConflict, "Для этого статуса нужна оплата части суммы заказа.")
			return
		}
		if update.Status == "ready" {
			update.Status = readyPaymentStatus(total, paid)
		}
	}
	_, err = tx.Exec(`UPDATE orders SET status = ?, closed_at = CASE
		WHEN ? <> 'closed' THEN NULL WHEN status = 'closed' THEN closed_at ELSE ? END WHERE id = ?`,
		update.Status, update.Status, time.Now().UTC(), id)
	if err != nil {
		internalError(w, err)
		return
	}
	if current.Status == "cancelled" && update.Status != "cancelled" {
		current.Status = update.Status
		if err := checkBooking(tx, current); err != nil {
			if errors.Is(err, errPostOccupied) {
				fail(w, 409, err.Error())
			} else {
				internalError(w, err)
			}
			return
		}
		if err := checkOrderStock(tx, int64(id)); err != nil {
			if errors.Is(err, errStockUnavailable) {
				fail(w, 409, errStockUnavailable.Error())
			} else {
				internalError(w, err)
			}
			return
		}
	}
	orders, err := readOrders(tx, "WHERE o.id = ?", id)
	if err != nil {
		internalError(w, err)
		return
	}
	if err := tx.Commit(); err != nil {
		internalError(w, err)
		return
	}
	respond(w, http.StatusOK, orders[0])
}

func main() {
	s, err := loadStore("data/shop.sqlite3")
	if err != nil {
		log.Fatal(err)
	}
	defer s.db.Close()
	mux := http.NewServeMux()
	mux.HandleFunc("/api/vehicles/", s.archiveVehicle)
	mux.HandleFunc("/api/customers", s.customers)
	mux.HandleFunc("/api/customers/", s.customerHistory)
	mux.HandleFunc("/api/employees", s.employees)
	mux.HandleFunc("/api/inventory", s.inventory)
	mux.HandleFunc("/api/payroll/operations", s.payrollOperations)
	mux.HandleFunc("/api/payroll/adjustments", s.payrollAdjustments)
	mux.HandleFunc("/api/payments", s.payments)
	mux.HandleFunc("/api/service-contacts", s.serviceContacts)
	mux.HandleFunc("/api/payroll", s.payroll)
	mux.HandleFunc("/api/payroll/accruals", s.payrollAccruals)
	mux.HandleFunc("/api/payroll/balances", s.payrollBalances)
	mux.HandleFunc("/api/backups", s.backups)
	mux.HandleFunc("/api/orders", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead:
			s.list(w, r)
		case http.MethodPost:
			s.create(w, r)
		default:
			w.Header().Set("Allow", "GET, HEAD, POST")
			fail(w, http.StatusMethodNotAllowed, "Метод не поддерживается.")
		}
	})
	mux.HandleFunc("/api/orders/", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/details") {
			id, err := strconv.ParseInt(strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/orders/"), "/details"), 10, 64)
			if err != nil || id < 1 {
				http.NotFound(w, r)
				return
			}
			s.updateOrderMetadata(w, r, id)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/approval") {
			id, ok := approvalOrderID(r.URL.Path)
			if !ok {
				http.NotFound(w, r)
				return
			}
			s.approveEstimate(w, r, id)
			return
		}
		id := strings.TrimPrefix(r.URL.Path, "/api/orders/")
		if id == "" || strings.Contains(id, "/") {
			http.NotFound(w, r)
			return
		}
		switch r.Method {
		case http.MethodPut:
			s.updateOrder(w, r)
		case http.MethodPatch:
			s.updateStatus(w, r)
		case http.MethodDelete:
			s.deleteOrder(w, r, id)
		default:
			w.Header().Set("Allow", "PUT, PATCH, DELETE")
			fail(w, http.StatusMethodNotAllowed, "Метод не поддерживается.")
		}
	})
	static := http.FileServer(http.Dir("frontend/dist"))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.NotFound(w, r)
			return
		}
		static.ServeHTTP(w, r)
	})
	addr := os.Getenv("LISTEN_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8080"
	}
	server := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	log.Printf("listening on %s", addr)
	log.Fatal(server.ListenAndServe())
}

var errInvalidSchedule = errors.New("Срок выдачи не может предшествовать визиту.")

func validDateValue(layout, value string) bool {
	parsed, err := time.Parse(layout, value)
	return err == nil && parsed.Year() >= 1 && parsed.Format(layout) == value
}

func validateSchedule(w http.ResponseWriter, o *order) bool {
	if o.VisitAt != "" && !validDateValue(visitTimeLayout, o.VisitAt) {
		fail(w, http.StatusBadRequest, "Проверьте начало визита.")
		return false
	}
	if o.PromisedAt != "" && !validDateValue(visitTimeLayout, o.PromisedAt) {
		fail(w, http.StatusBadRequest, "Проверьте поле «Обещанный срок выдачи».")
		return false
	}
	if o.VisitAt != "" && o.PromisedAt != "" && o.VisitAt > o.PromisedAt {
		fail(w, http.StatusBadRequest, "Срок выдачи не может предшествовать визиту.")
		return false
	}
	return true
}

func validateDue(w http.ResponseWriter, o *order) bool {
	if o.DueOn != "" {
		if parsed, err := time.Parse("2006-01-02", o.DueOn); err != nil || parsed.Format("2006-01-02") != o.DueOn {
			fail(w, http.StatusBadRequest, "Проверьте поле «Обещанная дата доплаты».")
			return false
		}
	}
	return true
}
