package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

// Vehicle — автомобиль.
type Vehicle struct {
	ID           int64  `json:"id"`
	Make         string `json:"make"`
	Model        string `json:"model"`
	Year         *int64 `json:"year,omitempty"`
	VIN          string `json:"vin,omitempty"`
	Plate        string `json:"plate,omitempty"`
	EngineCode   string `json:"engine_code,omitempty"`
	EngineCC     *int64 `json:"engine_cc,omitempty"`
	PowerKW      *int64 `json:"power_kw,omitempty"`
	Transmission string `json:"transmission,omitempty"`
	Fuel         string `json:"fuel,omitempty"`
	Color        string `json:"color,omitempty"`
	PurchasedOn  string `json:"purchased_on,omitempty"`
	SoldOn       string `json:"sold_on,omitempty"`
	Notes        string `json:"notes,omitempty"`
	OdometerKm   int64  `json:"odometer_km"`
	CreatedAt    string `json:"created_at"`
}

// VehicleInput — то, что приходит в API при создании/замене.
type VehicleInput struct {
	Make         string `json:"make"`
	Model        string `json:"model"`
	Year         *int64 `json:"year"`
	VIN          string `json:"vin"`
	Plate        string `json:"plate"`
	EngineCode   string `json:"engine_code"`
	EngineCC     *int64 `json:"engine_cc"`
	PowerKW      *int64 `json:"power_kw"`
	Transmission string `json:"transmission"`
	Fuel         string `json:"fuel"`
	Color        string `json:"color"`
	PurchasedOn  string `json:"purchased_on"`
	SoldOn       string `json:"sold_on"`
	Notes        string `json:"notes"`
}

func (in VehicleInput) validate() error {
	if strings.TrimSpace(in.Make) == "" {
		return invalid("make: обязательное поле")
	}
	if strings.TrimSpace(in.Model) == "" {
		return invalid("model: обязательное поле")
	}
	if in.PurchasedOn != "" && !isDate(in.PurchasedOn) {
		return invalid("purchased_on: ожидался формат YYYY-MM-DD")
	}
	if in.SoldOn != "" && !isDate(in.SoldOn) {
		return invalid("sold_on: ожидался формат YYYY-MM-DD")
	}
	return nil
}

const vehicleCols = `v.id, v.make, v.model, v.year, v.vin, v.plate, v.engine_code,
	v.engine_cc, v.power_kw, v.transmission, v.fuel, v.color, v.purchased_on,
	v.sold_on, v.notes, v.created_at, coalesce(o.km, 0)`

func scanVehicle(row interface{ Scan(...any) error }) (Vehicle, error) {
	var (
		v          Vehicle
		year       sql.NullInt64
		vin        sql.NullString
		plate      sql.NullString
		engineCode sql.NullString
		engineCC   sql.NullInt64
		powerKW    sql.NullInt64
		trans      sql.NullString
		fuel       sql.NullString
		color      sql.NullString
		purchased  sql.NullString
		sold       sql.NullString
		notes      sql.NullString
	)
	err := row.Scan(&v.ID, &v.Make, &v.Model, &year, &vin, &plate, &engineCode,
		&engineCC, &powerKW, &trans, &fuel, &color, &purchased, &sold, &notes,
		&v.CreatedAt, &v.OdometerKm)
	if err != nil {
		return v, err
	}
	v.Year = intPtr(year)
	v.VIN = strPtr(vin)
	v.Plate = strPtr(plate)
	v.EngineCode = strPtr(engineCode)
	v.EngineCC = intPtr(engineCC)
	v.PowerKW = intPtr(powerKW)
	v.Transmission = strPtr(trans)
	v.Fuel = strPtr(fuel)
	v.Color = strPtr(color)
	v.PurchasedOn = strPtr(purchased)
	v.SoldOn = strPtr(sold)
	v.Notes = strPtr(notes)
	return v, nil
}

// CreateVehicle добавляет автомобиль.
func (s *Store) CreateVehicle(ctx context.Context, in VehicleInput) (Vehicle, error) {
	if err := in.validate(); err != nil {
		return Vehicle{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Vehicle{}, err
	}
	defer tx.Rollback()

	res, err := tx.ExecContext(ctx, `INSERT INTO vehicles
		(make, model, year, vin, plate, engine_code, engine_cc, power_kw, transmission,
		 fuel, color, purchased_on, sold_on, notes)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		strings.TrimSpace(in.Make), strings.TrimSpace(in.Model), nullInt(in.Year),
		nullStr(in.VIN), nullStr(in.Plate), nullStr(in.EngineCode), nullInt(in.EngineCC),
		nullInt(in.PowerKW), nullStr(in.Transmission), nullStr(in.Fuel), nullStr(in.Color),
		nullStr(in.PurchasedOn), nullStr(in.SoldOn), nullStr(in.Notes))
	if err != nil {
		return Vehicle{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Vehicle{}, err
	}
	if err := audit(ctx, tx, "vehicle", id, "create", in); err != nil {
		return Vehicle{}, err
	}
	if err := tx.Commit(); err != nil {
		return Vehicle{}, err
	}
	return s.GetVehicle(ctx, id)
}

// ReplaceVehicle перезаписывает данные автомобиля (полная замена полей).
func (s *Store) ReplaceVehicle(ctx context.Context, id int64, in VehicleInput) (Vehicle, error) {
	if err := in.validate(); err != nil {
		return Vehicle{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Vehicle{}, err
	}
	defer tx.Rollback()

	res, err := tx.ExecContext(ctx, `UPDATE vehicles SET
		make=?, model=?, year=?, vin=?, plate=?, engine_code=?, engine_cc=?, power_kw=?,
		transmission=?, fuel=?, color=?, purchased_on=?, sold_on=?, notes=?,
		updated_at=strftime('%Y-%m-%dT%H:%M:%fZ','now')
		WHERE id=? AND deleted_at IS NULL`,
		strings.TrimSpace(in.Make), strings.TrimSpace(in.Model), nullInt(in.Year),
		nullStr(in.VIN), nullStr(in.Plate), nullStr(in.EngineCode), nullInt(in.EngineCC),
		nullInt(in.PowerKW), nullStr(in.Transmission), nullStr(in.Fuel), nullStr(in.Color),
		nullStr(in.PurchasedOn), nullStr(in.SoldOn), nullStr(in.Notes), id)
	if err != nil {
		return Vehicle{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return Vehicle{}, ErrNotFound
	}
	if err := audit(ctx, tx, "vehicle", id, "update", in); err != nil {
		return Vehicle{}, err
	}
	if err := tx.Commit(); err != nil {
		return Vehicle{}, err
	}
	return s.GetVehicle(ctx, id)
}

// GetVehicle возвращает автомобиль по id вместе с текущим пробегом.
func (s *Store) GetVehicle(ctx context.Context, id int64) (Vehicle, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+vehicleCols+`
		FROM vehicles v LEFT JOIN v_vehicle_odometer o ON o.vehicle_id = v.id
		WHERE v.id = ? AND v.deleted_at IS NULL`, id)
	v, err := scanVehicle(row)
	if err != nil {
		if err == sql.ErrNoRows {
			return Vehicle{}, ErrNotFound
		}
		return Vehicle{}, err
	}
	return v, nil
}

// ListVehicles возвращает все неудалённые автомобили.
func (s *Store) ListVehicles(ctx context.Context) ([]Vehicle, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+vehicleCols+`
		FROM vehicles v LEFT JOIN v_vehicle_odometer o ON o.vehicle_id = v.id
		WHERE v.deleted_at IS NULL ORDER BY v.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []Vehicle{}
	for rows.Next() {
		v, err := scanVehicle(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// OdometerReading — показание одометра.
type OdometerReading struct {
	ID        int64  `json:"id"`
	VehicleID int64  `json:"vehicle_id"`
	ReadOn    string `json:"read_on"`
	Km        int64  `json:"km"`
	Source    string `json:"source"`
	Note      string `json:"note,omitempty"`
	CreatedAt string `json:"created_at"`
}

// OdometerResult — ответ на добавление показания.
type OdometerResult struct {
	Reading    OdometerReading `json:"reading"`
	OdometerKm int64           `json:"odometer_km"`
	Warning    string          `json:"warning,omitempty"`
}

// AddOdometer записывает показание одометра и предупреждает, если пробег уменьшился.
func (s *Store) AddOdometer(ctx context.Context, vehicleID int64, readOn string, km int64, source, note string) (OdometerResult, error) {
	if err := requireDate("read_on", readOn); err != nil {
		return OdometerResult{}, err
	}
	if km < 0 {
		return OdometerResult{}, invalid("km: не может быть отрицательным")
	}
	if source == "" {
		source = "manual"
	}
	switch source {
	case "manual", "visit", "import":
	default:
		return OdometerResult{}, invalid("source: допустимо manual|visit|import")
	}
	if _, err := s.GetVehicle(ctx, vehicleID); err != nil {
		return OdometerResult{}, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return OdometerResult{}, err
	}
	defer tx.Rollback()

	res, err := tx.ExecContext(ctx,
		`INSERT INTO odometer_readings(vehicle_id, read_on, km, source, note) VALUES (?,?,?,?,?)`,
		vehicleID, readOn, km, source, nullStr(note))
	if err != nil {
		return OdometerResult{}, err
	}
	id, _ := res.LastInsertId()
	if err := audit(ctx, tx, "odometer", id, "create", map[string]any{"vehicle_id": vehicleID, "km": km, "read_on": readOn}); err != nil {
		return OdometerResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return OdometerResult{}, err
	}

	var current int64
	if err := s.db.QueryRowContext(ctx,
		`SELECT km FROM v_vehicle_odometer WHERE vehicle_id = ?`, vehicleID).Scan(&current); err != nil {
		return OdometerResult{}, err
	}
	out := OdometerResult{
		Reading:    OdometerReading{ID: id, VehicleID: vehicleID, ReadOn: readOn, Km: km, Source: source, Note: note},
		OdometerKm: current,
	}
	if km < current {
		out.Warning = fmt.Sprintf("пробег %d меньше уже известного %d — проверь, не опечатка ли", km, current)
	}
	return out, nil
}

// YearSpend — траты за год.
type YearSpend struct {
	Year  string `json:"year"`
	Count int64  `json:"visits"`
	Labor Money  `json:"labor"`
	Parts Money  `json:"parts"`
	Other Money  `json:"other"`
	Total Money  `json:"total"`
}

// VehicleSummary — сводка по машине.
type VehicleSummary struct {
	VehicleID   int64       `json:"vehicle_id"`
	Visits      int64       `json:"visits"`
	Spent       Money       `json:"spent"`
	Labor       Money       `json:"labor"`
	Parts       Money       `json:"parts"`
	Other       Money       `json:"other"`
	FirstKm     int64       `json:"first_km"`
	OdometerKm  int64       `json:"odometer_km"`
	KmTracked   int64       `json:"km_tracked"`
	RubPer1000  float64     `json:"rub_per_1000km"`
	AvgPerVisit Money       `json:"avg_per_visit"`
	FirstVisit  string      `json:"first_visit_on,omitempty"`
	LastVisit   string      `json:"last_visit_on,omitempty"`
	LastShop    string      `json:"last_shop,omitempty"`
	ByYear      []YearSpend `json:"by_year"`
}

// Summary считает сводку: суммы, ₽/1000 км, разрез по годам.
func (s *Store) Summary(ctx context.Context, vehicleID int64) (VehicleSummary, error) {
	if _, err := s.GetVehicle(ctx, vehicleID); err != nil {
		return VehicleSummary{}, err
	}
	var out VehicleSummary
	out.VehicleID = vehicleID
	var firstVisit, lastVisit, lastShop sql.NullString
	err := s.db.QueryRowContext(ctx, `SELECT visits, spent, labor, parts, other, first_km, odometer_km,
			first_visit_on, last_visit_on
		FROM v_vehicle_summary WHERE vehicle_id = ?`, vehicleID).
		Scan(&out.Visits, &out.Spent, &out.Labor, &out.Parts, &out.Other,
			&out.FirstKm, &out.OdometerKm, &firstVisit, &lastVisit)
	if err != nil {
		return out, err
	}
	out.FirstVisit = strPtr(firstVisit)
	out.LastVisit = strPtr(lastVisit)
	out.KmTracked = out.OdometerKm - out.FirstKm
	// ₽/1000 км имеет смысл только когда есть интервал между визитами:
	// при одном визите вся сумма делится на пробег «после», и цифра врёт на порядок.
	if out.Visits >= 2 && out.KmTracked > 0 && out.Spent > 0 {
		out.RubPer1000 = float64(out.Spent) / 100 / float64(out.KmTracked) * 1000
	}
	if out.Visits > 0 {
		out.AvgPerVisit = Money(int64(out.Spent) / out.Visits)
	}
	_ = s.db.QueryRowContext(ctx, `SELECT s.name FROM visits v JOIN shops s ON s.id = v.shop_id
		WHERE v.vehicle_id = ? AND v.deleted_at IS NULL ORDER BY v.visited_on DESC, v.id DESC LIMIT 1`,
		vehicleID).Scan(&lastShop)
	out.LastShop = strPtr(lastShop)

	rows, err := s.db.QueryContext(ctx, `SELECT substr(visited_on,1,4) AS y, CAST(count(*) AS INTEGER),
			CAST(sum(labor) AS INTEGER), CAST(sum(parts) AS INTEGER), CAST(sum(other) AS INTEGER),
			CAST(sum(total) AS INTEGER)
		FROM v_visit_totals WHERE vehicle_id = ? AND deleted_at IS NULL
		GROUP BY y ORDER BY y`, vehicleID)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	out.ByYear = []YearSpend{}
	for rows.Next() {
		var y YearSpend
		if err := rows.Scan(&y.Year, &y.Count, &y.Labor, &y.Parts, &y.Other, &y.Total); err != nil {
			return out, err
		}
		out.ByYear = append(out.ByYear, y)
	}
	return out, rows.Err()
}
