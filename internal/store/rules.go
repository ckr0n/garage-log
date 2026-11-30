package store

import (
	"context"
	"database/sql"
	"strings"
	"time"
)

// Deferred — найденная, но отложенная работа.
type Deferred struct {
	ID           int64  `json:"id"`
	VehicleID    int64  `json:"vehicle_id"`
	FoundVisitID *int64 `json:"found_visit_id,omitempty"`
	Title        string `json:"title"`
	Symptom      string `json:"symptom,omitempty"`
	EstCost      Money  `json:"est_cost,omitempty"`
	Priority     int64  `json:"priority"`
	Status       string `json:"status"`
	Note         string `json:"note,omitempty"`
	CreatedAt    string `json:"created_at"`
}

// DeferredInput — вход для отложенной работы.
type DeferredInput struct {
	FoundVisitID *int64 `json:"found_visit_id"`
	Title        string `json:"title"`
	Symptom      string `json:"symptom"`
	EstCost      Money  `json:"est_cost"`
	Priority     int64  `json:"priority"`
	Note         string `json:"note"`
}

// CreateDeferred добавляет отложенную работу.
func (s *Store) CreateDeferred(ctx context.Context, vehicleID int64, in DeferredInput) (Deferred, error) {
	if strings.TrimSpace(in.Title) == "" {
		return Deferred{}, invalid("title: обязательное поле")
	}
	if in.Priority == 0 {
		in.Priority = 2
	}
	if in.Priority < 1 || in.Priority > 3 {
		return Deferred{}, invalid("priority: 1 (критично), 2 (планово), 3 (мелочь)")
	}
	if _, err := s.GetVehicle(ctx, vehicleID); err != nil {
		return Deferred{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Deferred{}, err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `INSERT INTO deferred
		(vehicle_id, found_visit_id, title, symptom, est_cost, priority, note)
		VALUES (?,?,?,?,?,?,?)`,
		vehicleID, nullInt(in.FoundVisitID), strings.TrimSpace(in.Title), nullStr(in.Symptom),
		int64(in.EstCost), in.Priority, nullStr(in.Note))
	if err != nil {
		return Deferred{}, err
	}
	id, _ := res.LastInsertId()
	if err := audit(ctx, tx, "deferred", id, "create", in); err != nil {
		return Deferred{}, err
	}
	if err := tx.Commit(); err != nil {
		return Deferred{}, err
	}
	return s.GetDeferred(ctx, id)
}

// GetDeferred возвращает одну отложенную работу.
func (s *Store) GetDeferred(ctx context.Context, id int64) (Deferred, error) {
	var (
		d          Deferred
		foundVisit sql.NullInt64
		symptom    sql.NullString
		estCost    sql.NullInt64
		note       sql.NullString
	)
	err := s.db.QueryRowContext(ctx, `SELECT id, vehicle_id, found_visit_id, title, symptom, est_cost,
			priority, status, note, created_at
		FROM deferred WHERE id = ?`, id).
		Scan(&d.ID, &d.VehicleID, &foundVisit, &d.Title, &symptom, &estCost, &d.Priority,
			&d.Status, &note, &d.CreatedAt)
	if err == sql.ErrNoRows {
		return d, ErrNotFound
	}
	if err != nil {
		return d, err
	}
	d.FoundVisitID = intPtr(foundVisit)
	d.Symptom = strPtr(symptom)
	d.EstCost = Money(estCost.Int64)
	d.Note = strPtr(note)
	return d, nil
}

// ListDeferred возвращает отложенные работы (status = "" — все).
func (s *Store) ListDeferred(ctx context.Context, vehicleID int64, status string) ([]Deferred, error) {
	if _, err := s.GetVehicle(ctx, vehicleID); err != nil {
		return nil, err
	}
	q := `SELECT id, vehicle_id, found_visit_id, title, symptom, est_cost, priority, status, note, created_at
		FROM deferred WHERE vehicle_id = ?`
	args := []any{vehicleID}
	if status != "" {
		switch status {
		case "open", "done", "dropped":
			q += " AND status = ?"
			args = append(args, status)
		default:
			return nil, invalid("status: допустимо open|done|dropped")
		}
	}
	q += " ORDER BY CASE status WHEN 'open' THEN 0 ELSE 1 END, priority, id"
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Deferred{}
	for rows.Next() {
		var (
			d          Deferred
			foundVisit sql.NullInt64
			symptom    sql.NullString
			estCost    sql.NullInt64
			note       sql.NullString
		)
		if err := rows.Scan(&d.ID, &d.VehicleID, &foundVisit, &d.Title, &symptom, &estCost,
			&d.Priority, &d.Status, &note, &d.CreatedAt); err != nil {
			return nil, err
		}
		d.FoundVisitID = intPtr(foundVisit)
		d.Symptom = strPtr(symptom)
		d.EstCost = Money(estCost.Int64)
		d.Note = strPtr(note)
		out = append(out, d)
	}
	return out, rows.Err()
}

// DeferredPatch — частичное обновление отложенной работы.
type DeferredPatch struct {
	Status   *string `json:"status"`
	Priority *int64  `json:"priority"`
	EstCost  *Money  `json:"est_cost"`
	Note     *string `json:"note"`
}

// PatchDeferred обновляет статус/приоритет/оценку отложенной работы.
func (s *Store) PatchDeferred(ctx context.Context, id int64, p DeferredPatch) (Deferred, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Deferred{}, err
	}
	defer tx.Rollback()
	if p.Status != nil {
		switch *p.Status {
		case "open", "done", "dropped":
		default:
			return Deferred{}, invalid("status: допустимо open|done|dropped")
		}
		if _, err := tx.ExecContext(ctx, `UPDATE deferred SET status=?, updated_at=strftime('%Y-%m-%dT%H:%M:%fZ','now') WHERE id=?`, *p.Status, id); err != nil {
			return Deferred{}, err
		}
	}
	if p.Priority != nil {
		if *p.Priority < 1 || *p.Priority > 3 {
			return Deferred{}, invalid("priority: 1..3")
		}
		if _, err := tx.ExecContext(ctx, `UPDATE deferred SET priority=?, updated_at=strftime('%Y-%m-%dT%H:%M:%fZ','now') WHERE id=?`, *p.Priority, id); err != nil {
			return Deferred{}, err
		}
	}
	if p.EstCost != nil {
		if _, err := tx.ExecContext(ctx, `UPDATE deferred SET est_cost=?, updated_at=strftime('%Y-%m-%dT%H:%M:%fZ','now') WHERE id=?`, int64(*p.EstCost), id); err != nil {
			return Deferred{}, err
		}
	}
	if p.Note != nil {
		if _, err := tx.ExecContext(ctx, `UPDATE deferred SET note=?, updated_at=strftime('%Y-%m-%dT%H:%M:%fZ','now') WHERE id=?`, nullStr(*p.Note), id); err != nil {
			return Deferred{}, err
		}
	}
	if err := audit(ctx, tx, "deferred", id, "update", p); err != nil {
		return Deferred{}, err
	}
	if err := tx.Commit(); err != nil {
		return Deferred{}, err
	}
	return s.GetDeferred(ctx, id)
}

// Rule — правило регламента.
type Rule struct {
	ID             int64  `json:"id"`
	VehicleID      int64  `json:"vehicle_id"`
	Title          string `json:"title"`
	MatchPattern   string `json:"match_pattern,omitempty"`
	IntervalKm     *int64 `json:"interval_km,omitempty"`
	IntervalMonths *int64 `json:"interval_months,omitempty"`
	LastDoneOn     string `json:"last_done_on,omitempty"`
	LastKm         *int64 `json:"last_km,omitempty"`
	Active         bool   `json:"active"`
	Note           string `json:"note,omitempty"`
	CreatedAt      string `json:"created_at"`
}

// RuleInput — вход для правила.
type RuleInput struct {
	Title          string `json:"title"`
	MatchPattern   string `json:"match_pattern"`
	IntervalKm     *int64 `json:"interval_km"`
	IntervalMonths *int64 `json:"interval_months"`
	LastDoneOn     string `json:"last_done_on"`
	LastKm         *int64 `json:"last_km"`
	Note           string `json:"note"`
	Active         *bool  `json:"active"`
}

// CreateRule добавляет правило регламента.
func (s *Store) CreateRule(ctx context.Context, vehicleID int64, in RuleInput) (Rule, error) {
	if strings.TrimSpace(in.Title) == "" {
		return Rule{}, invalid("title: обязательное поле")
	}
	if in.IntervalKm == nil && in.IntervalMonths == nil {
		return Rule{}, invalid("нужен хотя бы один интервал: interval_km или interval_months")
	}
	if in.IntervalKm != nil && *in.IntervalKm <= 0 {
		return Rule{}, invalid("interval_km: должен быть больше нуля")
	}
	if in.IntervalMonths != nil && *in.IntervalMonths <= 0 {
		return Rule{}, invalid("interval_months: должен быть больше нуля")
	}
	if in.LastDoneOn != "" && !isDate(in.LastDoneOn) {
		return Rule{}, invalid("last_done_on: ожидался формат YYYY-MM-DD")
	}
	if _, err := s.GetVehicle(ctx, vehicleID); err != nil {
		return Rule{}, err
	}
	active := true
	if in.Active != nil {
		active = *in.Active
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Rule{}, err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `INSERT INTO maintenance_rules
		(vehicle_id, title, match_pattern, interval_km, interval_months, last_done_on, last_km, active, note)
		VALUES (?,?,?,?,?,?,?,?,?)`,
		vehicleID, strings.TrimSpace(in.Title), nullStr(strings.ToLower(strings.TrimSpace(in.MatchPattern))),
		nullInt(in.IntervalKm), nullInt(in.IntervalMonths), nullStr(in.LastDoneOn), nullInt(in.LastKm),
		boolToInt(active), nullStr(in.Note))
	if err != nil {
		return Rule{}, err
	}
	id, _ := res.LastInsertId()
	if err := audit(ctx, tx, "rule", id, "create", in); err != nil {
		return Rule{}, err
	}
	if err := tx.Commit(); err != nil {
		return Rule{}, err
	}
	return s.getRule(ctx, id)
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (s *Store) getRule(ctx context.Context, id int64) (Rule, error) {
	var (
		r              Rule
		match          sql.NullString
		intervalKm     sql.NullInt64
		intervalMonths sql.NullInt64
		lastDoneOn     sql.NullString
		lastKm         sql.NullInt64
		note           sql.NullString
		active         int
	)
	err := s.db.QueryRowContext(ctx, `SELECT id, vehicle_id, title, match_pattern, interval_km,
			interval_months, last_done_on, last_km, active, note, created_at
		FROM maintenance_rules WHERE id = ?`, id).
		Scan(&r.ID, &r.VehicleID, &r.Title, &match, &intervalKm, &intervalMonths, &lastDoneOn,
			&lastKm, &active, &note, &r.CreatedAt)
	if err == sql.ErrNoRows {
		return r, ErrNotFound
	}
	if err != nil {
		return r, err
	}
	r.MatchPattern = strPtr(match)
	r.IntervalKm = intPtr(intervalKm)
	r.IntervalMonths = intPtr(intervalMonths)
	r.LastDoneOn = strPtr(lastDoneOn)
	r.LastKm = intPtr(lastKm)
	r.Active = active == 1
	r.Note = strPtr(note)
	return r, nil
}

// Due — правило с рассчитанным сроком.
type Due struct {
	RuleID         int64  `json:"rule_id"`
	Title          string `json:"title"`
	IntervalKm     *int64 `json:"interval_km,omitempty"`
	IntervalMonths *int64 `json:"interval_months,omitempty"`
	LastDoneOn     string `json:"last_done_on,omitempty"`
	LastKm         *int64 `json:"last_km,omitempty"`
	DueKm          *int64 `json:"due_km,omitempty"`
	DueOn          string `json:"due_on,omitempty"`
	RemainingKm    *int64 `json:"remaining_km,omitempty"`
	DaysLeft       *int64 `json:"days_left,omitempty"`
	Status         string `json:"status"` // ok | soon | overdue | unknown
}

// DueList считает, что и когда пора делать.
func (s *Store) DueList(ctx context.Context, vehicleID int64) ([]Due, error) {
	if _, err := s.GetVehicle(ctx, vehicleID); err != nil {
		return nil, err
	}
	var current int64
	if err := s.db.QueryRowContext(ctx, `SELECT km FROM v_vehicle_odometer WHERE vehicle_id = ?`, vehicleID).Scan(&current); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT rule_id, title, interval_km, interval_months,
			last_done_on, last_km, due_km, due_on
		FROM v_due WHERE vehicle_id = ? AND active = 1 ORDER BY due_km, due_on`, vehicleID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	now := s.now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	out := []Due{}
	for rows.Next() {
		var (
			d          Due
			intervalKm sql.NullInt64
			intervalMo sql.NullInt64
			lastDone   sql.NullString
			lastKm     sql.NullInt64
			dueKm      sql.NullInt64
			dueOn      sql.NullString
		)
		if err := rows.Scan(&d.RuleID, &d.Title, &intervalKm, &intervalMo, &lastDone,
			&lastKm, &dueKm, &dueOn); err != nil {
			return nil, err
		}
		d.IntervalKm = intPtr(intervalKm)
		d.IntervalMonths = intPtr(intervalMo)
		d.LastDoneOn = strPtr(lastDone)
		d.LastKm = intPtr(lastKm)
		d.DueKm = intPtr(dueKm)
		d.DueOn = strPtr(dueOn)

		overdue, soon := false, false
		if d.DueKm != nil {
			rem := *d.DueKm - current
			d.RemainingKm = &rem
			switch {
			case rem < 0:
				overdue = true
			case d.IntervalKm != nil && *d.IntervalKm > 0 && rem*5 <= *d.IntervalKm:
				soon = true
			}
		}
		if d.DueOn != "" {
			if t, err := time.Parse("2006-01-02", d.DueOn); err == nil {
				days := int64(t.Sub(today).Hours() / 24)
				d.DaysLeft = &days
				switch {
				case days < 0:
					overdue = true
				case days <= 30:
					soon = true
				}
			}
		}
		switch {
		case overdue:
			d.Status = "overdue"
		case soon:
			d.Status = "soon"
		case d.DueKm == nil && d.DueOn == "":
			d.Status = "unknown"
		default:
			d.Status = "ok"
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// PartLife — история установки деталей с пробегом до следующей замены.
type PartLife struct {
	Name       string  `json:"name"`
	Brand      string  `json:"brand,omitempty"`
	PartNumber string  `json:"part_number,omitempty"`
	VisitedOn  string  `json:"visited_on"`
	OdometerKm *int64  `json:"odometer_km,omitempty"`
	Qty        float64 `json:"qty"`
	UnitPrice  Money   `json:"unit_price"`
	RunKm      *int64  `json:"run_km,omitempty"`
	NextOn     string  `json:"next_on,omitempty"`
}

// PartLifeList — ресурс деталей по машине.
func (s *Store) PartLifeList(ctx context.Context, vehicleID int64) ([]PartLife, error) {
	if _, err := s.GetVehicle(ctx, vehicleID); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT name, coalesce(brand,''), coalesce(part_number,''),
			visited_on, odometer_km, qty, unit_price, run_km, coalesce(next_on,'')
		FROM v_part_life WHERE vehicle_id = ? ORDER BY name, visited_on`, vehicleID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PartLife{}
	for rows.Next() {
		var (
			p   PartLife
			odo sql.NullInt64
			run sql.NullInt64
		)
		if err := rows.Scan(&p.Name, &p.Brand, &p.PartNumber, &p.VisitedOn, &odo, &p.Qty,
			&p.UnitPrice, &run, &p.NextOn); err != nil {
			return nil, err
		}
		p.OdometerKm = intPtr(odo)
		p.RunKm = intPtr(run)
		out = append(out, p)
	}
	return out, rows.Err()
}
