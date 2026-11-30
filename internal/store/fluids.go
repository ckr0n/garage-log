package store

import (
	"context"
	"database/sql"
	"strings"
)

// FluidReading — замер уровня или долив жидкости.
type FluidReading struct {
	ID        int64  `json:"id"`
	VehicleID int64  `json:"vehicle_id"`
	Fluid     string `json:"fluid"`
	CheckedOn string `json:"checked_on"`
	Km        int64  `json:"km"`
	Action    string `json:"action"`
	AmountMl  *int64 `json:"amount_ml,omitempty"`
	Level     string `json:"level,omitempty"`
	Note      string `json:"note,omitempty"`
	CreatedAt string `json:"created_at"`
}

// FluidInput — вход для замера/долива.
type FluidInput struct {
	Fluid     string `json:"fluid"`
	CheckedOn string `json:"checked_on"`
	Km        int64  `json:"km"`
	Action    string `json:"action"`
	AmountMl  *int64 `json:"amount_ml"`
	Level     string `json:"level"`
	Note      string `json:"note"`
}

var fluidKinds = map[string]bool{
	"engine_oil": true, "coolant": true, "brake": true,
	"transmission": true, "washer": true, "power_steering": true,
}

func (in *FluidInput) normalize() error {
	if strings.TrimSpace(in.Fluid) == "" {
		in.Fluid = "engine_oil"
	}
	if !fluidKinds[in.Fluid] {
		return invalid("fluid: допустимо engine_oil|coolant|brake|transmission|washer|power_steering")
	}
	if err := requireDate("checked_on", in.CheckedOn); err != nil {
		return err
	}
	if in.Km < 0 {
		return invalid("km: не может быть отрицательным")
	}
	if strings.TrimSpace(in.Action) == "" {
		in.Action = "check"
	}
	switch in.Action {
	case "check", "topup", "change":
	default:
		return invalid("action: допустимо check|topup|change")
	}
	if in.Action == "topup" && (in.AmountMl == nil || *in.AmountMl <= 0) {
		return invalid("amount_ml: для долива нужно, сколько долито (мл)")
	}
	if in.Level != "" {
		switch in.Level {
		case "below_min", "min", "mid", "max":
		default:
			return invalid("level: допустимо below_min|min|mid|max")
		}
	}
	return nil
}

// AddFluidReading записывает замер уровня или долив.
func (s *Store) AddFluidReading(ctx context.Context, vehicleID int64, in FluidInput) (FluidReading, error) {
	if err := in.normalize(); err != nil {
		return FluidReading{}, err
	}
	if _, err := s.GetVehicle(ctx, vehicleID); err != nil {
		return FluidReading{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return FluidReading{}, err
	}
	defer tx.Rollback()

	res, err := tx.ExecContext(ctx, `INSERT INTO fluid_readings
		(vehicle_id, fluid, checked_on, km, action, amount_ml, level, note)
		VALUES (?,?,?,?,?,?,?,?)`,
		vehicleID, in.Fluid, in.CheckedOn, in.Km, in.Action, nullInt(in.AmountMl),
		nullStr(in.Level), nullStr(in.Note))
	if err != nil {
		return FluidReading{}, err
	}
	id, _ := res.LastInsertId()
	if err := audit(ctx, tx, "fluid", id, "create", in); err != nil {
		return FluidReading{}, err
	}
	if err := tx.Commit(); err != nil {
		return FluidReading{}, err
	}
	return s.getFluid(ctx, id)
}

func (s *Store) getFluid(ctx context.Context, id int64) (FluidReading, error) {
	var (
		r      FluidReading
		amount sql.NullInt64
		level  sql.NullString
		note   sql.NullString
	)
	err := s.db.QueryRowContext(ctx, `SELECT id, vehicle_id, fluid, checked_on, km, action,
			amount_ml, level, note, created_at
		FROM fluid_readings WHERE id = ?`, id).
		Scan(&r.ID, &r.VehicleID, &r.Fluid, &r.CheckedOn, &r.Km, &r.Action,
			&amount, &level, &note, &r.CreatedAt)
	if err == sql.ErrNoRows {
		return r, ErrNotFound
	}
	if err != nil {
		return r, err
	}
	r.AmountMl = intPtr(amount)
	r.Level = strPtr(level)
	r.Note = strPtr(note)
	return r, nil
}

// FluidInterval — отрезок между доливами.
type FluidInterval struct {
	FromOn    string  `json:"from_on"`
	FromKm    int64   `json:"from_km"`
	ToOn      string  `json:"to_on"`
	ToKm      int64   `json:"to_km"`
	Km        int64   `json:"km"`
	AmountMl  int64   `json:"amount_ml"`
	MlPer1000 float64 `json:"ml_per_1000km"`
}

// FluidReport — расход жидкости по интервалам.
type FluidReport struct {
	VehicleID    int64           `json:"vehicle_id"`
	Fluid        string          `json:"fluid"`
	Readings     []FluidReading  `json:"readings"`
	Intervals    []FluidInterval `json:"intervals"`
	TotalTopupMl int64           `json:"total_topup_ml"`
	TotalKm      int64           `json:"total_km"`
	MlPer1000    float64         `json:"ml_per_1000km"`
	Verdict      string          `json:"verdict"`
	LastLevel    string          `json:"last_level,omitempty"`
	LastCheck    string          `json:"last_check_on,omitempty"`
}

// oilVerdict — пороги для Z16XEP, проверенные на этой машине опытом, а не рекламой.
func oilVerdict(mlPer1000 float64, hasData bool) string {
	if !hasData {
		return "нет данных: нужен хотя бы один интервал «долив → долив»"
	}
	switch {
	case mlPer1000 <= 200:
		return "норма (до 200 мл/1000 км)"
	case mlPer1000 <= 500:
		return "повышенный (200-500 мл/1000 км): наблюдать, искать течи"
	default:
		return "высокий (больше 500 мл/1000 км): причина не устранена — кольца, колпачки или течь"
	}
}

// FluidReport собирает историю замеров и расход по интервалам.
func (s *Store) FluidReport(ctx context.Context, vehicleID int64, fluid string) (FluidReport, error) {
	if strings.TrimSpace(fluid) == "" {
		fluid = "engine_oil"
	}
	if !fluidKinds[fluid] {
		return FluidReport{}, invalid("fluid: допустимо engine_oil|coolant|brake|transmission|washer|power_steering")
	}
	if _, err := s.GetVehicle(ctx, vehicleID); err != nil {
		return FluidReport{}, err
	}
	out := FluidReport{VehicleID: vehicleID, Fluid: fluid, Readings: []FluidReading{}, Intervals: []FluidInterval{}}

	rows, err := s.db.QueryContext(ctx, `SELECT id, vehicle_id, fluid, checked_on, km, action,
			amount_ml, level, note, created_at
		FROM fluid_readings WHERE vehicle_id = ? AND fluid = ? ORDER BY km, id`, vehicleID, fluid)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var (
			r      FluidReading
			amount sql.NullInt64
			level  sql.NullString
			note   sql.NullString
		)
		if err := rows.Scan(&r.ID, &r.VehicleID, &r.Fluid, &r.CheckedOn, &r.Km, &r.Action,
			&amount, &level, &note, &r.CreatedAt); err != nil {
			return out, err
		}
		r.AmountMl = intPtr(amount)
		r.Level = strPtr(level)
		r.Note = strPtr(note)
		out.Readings = append(out.Readings, r)
	}
	if err := rows.Err(); err != nil {
		return out, err
	}

	// Интервалы считаются по доливам: от долива до следующего долива.
	var prev *FluidReading
	for i := range out.Readings {
		r := out.Readings[i]
		if r.Action == "topup" && r.AmountMl != nil {
			out.TotalTopupMl += *r.AmountMl
			if prev != nil && r.Km > prev.Km {
				km := r.Km - prev.Km
				out.Intervals = append(out.Intervals, FluidInterval{
					FromOn: prev.CheckedOn, FromKm: prev.Km,
					ToOn: r.CheckedOn, ToKm: r.Km,
					Km: km, AmountMl: *r.AmountMl,
					MlPer1000: float64(*r.AmountMl) / float64(km) * 1000,
				})
			}
			prev = &out.Readings[i]
		}
	}
	// Общий пробег — от первой записи журнала до последнего долива.
	if prev != nil && len(out.Readings) > 0 && prev.Km > out.Readings[0].Km {
		out.TotalKm = prev.Km - out.Readings[0].Km
	}
	if out.TotalKm > 0 && out.TotalTopupMl > 0 {
		out.MlPer1000 = float64(out.TotalTopupMl) / float64(out.TotalKm) * 1000
	}
	if len(out.Readings) > 0 {
		last := out.Readings[len(out.Readings)-1]
		out.LastLevel = last.Level
		out.LastCheck = last.CheckedOn
	}
	out.Verdict = oilVerdict(out.MlPer1000, len(out.Intervals) > 0)
	return out, nil
}
