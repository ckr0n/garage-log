package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

// VisitPatch — правка шапки визита. Строки работ и запчастей здесь не трогаются:
// для них есть отдельные ручки POST/PATCH/DELETE /v1/works|parts.
type VisitPatch struct {
	VisitedOn         *string `json:"visited_on"`
	OdometerKm        *int64  `json:"odometer_km"`
	ShopID            *int64  `json:"shop_id"`
	Reason            *string `json:"reason"`
	Note              *string `json:"note"`
	OtherCost         *Money  `json:"other_cost"`
	WarrantyUntilDate *string `json:"warranty_until_date"`
	WarrantyUntilKm   *int64  `json:"warranty_until_km"`
}

// PatchVisit правит шапку визита и синхронно поправляет показание одометра,
// которое этот визит породил.
func (s *Store) PatchVisit(ctx context.Context, id int64, p VisitPatch) (Visit, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Visit{}, err
	}
	defer tx.Rollback()

	var (
		vehicleID int64
		oldKm     sql.NullInt64
		oldOn     string
	)
	err = tx.QueryRowContext(ctx,
		`SELECT vehicle_id, odometer_km, visited_on FROM visits WHERE id = ? AND deleted_at IS NULL`, id).
		Scan(&vehicleID, &oldKm, &oldOn)
	if err == sql.ErrNoRows {
		return Visit{}, ErrNotFound
	}
	if err != nil {
		return Visit{}, err
	}

	sets := []string{}
	args := []any{}
	if p.VisitedOn != nil {
		if err := requireDate("visited_on", *p.VisitedOn); err != nil {
			return Visit{}, err
		}
		sets = append(sets, "visited_on = ?")
		args = append(args, *p.VisitedOn)
	}
	if p.OdometerKm != nil {
		if *p.OdometerKm < 0 {
			return Visit{}, invalid("odometer_km: не может быть отрицательным")
		}
		sets = append(sets, "odometer_km = ?")
		args = append(args, *p.OdometerKm)
	}
	if p.Reason != nil {
		sets = append(sets, "reason = ?")
		args = append(args, nullStr(*p.Reason))
	}
	if p.Note != nil {
		sets = append(sets, "note = ?")
		args = append(args, nullStr(*p.Note))
	}
	if p.ShopID != nil {
		if *p.ShopID == 0 {
			sets = append(sets, "shop_id = ?")
			args = append(args, nil)
		} else {
			var n int
			if err := tx.QueryRowContext(ctx,
				`SELECT count(*) FROM shops WHERE id = ? AND deleted_at IS NULL`, *p.ShopID).Scan(&n); err != nil {
				return Visit{}, err
			}
			if n == 0 {
				return Visit{}, invalid("shop_id %d: сервис не найден", *p.ShopID)
			}
			sets = append(sets, "shop_id = ?")
			args = append(args, *p.ShopID)
		}
	}
	if p.OtherCost != nil {
		if *p.OtherCost < 0 {
			return Visit{}, invalid("other_cost: не может быть отрицательным")
		}
		sets = append(sets, "other_cost = ?")
		args = append(args, int64(*p.OtherCost))
	}
	if p.WarrantyUntilDate != nil {
		if *p.WarrantyUntilDate != "" && !isDate(*p.WarrantyUntilDate) {
			return Visit{}, invalid("warranty_until_date: ожидался формат YYYY-MM-DD")
		}
		sets = append(sets, "warranty_until_date = ?")
		args = append(args, nullStr(*p.WarrantyUntilDate))
	}
	if p.WarrantyUntilKm != nil {
		sets = append(sets, "warranty_until_km = ?")
		args = append(args, *p.WarrantyUntilKm)
	}
	if len(sets) == 0 {
		return Visit{}, invalid("нечего менять: передай хотя бы одно поле")
	}
	sets = append(sets, "updated_at = strftime('%Y-%m-%dT%H:%M:%fZ','now')")
	args = append(args, id)
	if _, err := tx.ExecContext(ctx,
		`UPDATE visits SET `+strings.Join(sets, ", ")+` WHERE id = ?`, args...); err != nil {
		return Visit{}, err
	}

	// Показание одометра, порождённое визитом, должно поехать вместе с ним,
	// иначе в истории пробега останется фантомная цифра.
	if p.OdometerKm != nil || p.VisitedOn != nil {
		newKm := oldKm.Int64
		if p.OdometerKm != nil {
			newKm = *p.OdometerKm
		}
		newOn := oldOn
		if p.VisitedOn != nil {
			newOn = *p.VisitedOn
		}
		if oldKm.Valid {
			if _, err := tx.ExecContext(ctx, `UPDATE odometer_readings SET km = ?, read_on = ?
					WHERE vehicle_id = ? AND source = 'visit' AND km = ? AND read_on = ?`,
				newKm, newOn, vehicleID, oldKm.Int64, oldOn); err != nil {
				return Visit{}, err
			}
		} else if p.OdometerKm != nil {
			if _, err := tx.ExecContext(ctx, `INSERT INTO odometer_readings(vehicle_id, read_on, km, source, note)
					VALUES (?,?,?,'visit','визит')`, vehicleID, newOn, newKm); err != nil {
				return Visit{}, err
			}
		}
	}

	if err := audit(ctx, tx, "visit", id, "update", p); err != nil {
		return Visit{}, err
	}
	if err := tx.Commit(); err != nil {
		return Visit{}, err
	}
	return s.GetVisit(ctx, id)
}

// PatchRule правит правило регламента.
type RulePatch struct {
	Title          *string `json:"title"`
	MatchPattern   *string `json:"match_pattern"`
	IntervalKm     *int64  `json:"interval_km"`
	IntervalMonths *int64  `json:"interval_months"`
	LastDoneOn     *string `json:"last_done_on"`
	LastKm         *int64  `json:"last_km"`
	Active         *bool   `json:"active"`
	Note           *string `json:"note"`
}

// PatchRule обновляет поля правила регламента.
func (s *Store) PatchRule(ctx context.Context, id int64, p RulePatch) (Rule, error) {
	sets := []string{}
	args := []any{}
	if p.Title != nil {
		if strings.TrimSpace(*p.Title) == "" {
			return Rule{}, invalid("title: не может быть пустым")
		}
		sets = append(sets, "title = ?")
		args = append(args, strings.TrimSpace(*p.Title))
	}
	if p.MatchPattern != nil {
		sets = append(sets, "match_pattern = ?")
		args = append(args, nullStr(strings.ToLower(strings.TrimSpace(*p.MatchPattern))))
	}
	if p.IntervalKm != nil {
		if *p.IntervalKm < 0 {
			return Rule{}, invalid("interval_km: не может быть отрицательным")
		}
		sets = append(sets, "interval_km = ?")
		args = append(args, *p.IntervalKm)
	}
	if p.IntervalMonths != nil {
		if *p.IntervalMonths < 0 {
			return Rule{}, invalid("interval_months: не может быть отрицательным")
		}
		sets = append(sets, "interval_months = ?")
		args = append(args, *p.IntervalMonths)
	}
	if p.LastDoneOn != nil {
		if *p.LastDoneOn != "" && !isDate(*p.LastDoneOn) {
			return Rule{}, invalid("last_done_on: ожидался формат YYYY-MM-DD")
		}
		sets = append(sets, "last_done_on = ?")
		args = append(args, nullStr(*p.LastDoneOn))
	}
	if p.LastKm != nil {
		sets = append(sets, "last_km = ?")
		args = append(args, *p.LastKm)
	}
	if p.Active != nil {
		sets = append(sets, "active = ?")
		args = append(args, boolToInt(*p.Active))
	}
	if p.Note != nil {
		sets = append(sets, "note = ?")
		args = append(args, nullStr(*p.Note))
	}
	if len(sets) == 0 {
		return Rule{}, invalid("нечего менять")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Rule{}, err
	}
	defer tx.Rollback()
	args = append(args, id)
	res, err := tx.ExecContext(ctx, `UPDATE maintenance_rules SET `+strings.Join(sets, ", ")+` WHERE id = ?`, args...)
	if err != nil {
		return Rule{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return Rule{}, ErrNotFound
	}
	if err := audit(ctx, tx, "rule", id, "update", p); err != nil {
		return Rule{}, err
	}
	if err := tx.Commit(); err != nil {
		return Rule{}, err
	}
	return s.getRule(ctx, id)
}

// DeleteOdometerReading удаляет ошибочное показание одометра.
func (s *Store) DeleteOdometerReading(ctx context.Context, id int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `DELETE FROM odometer_readings WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	if err := audit(ctx, tx, "odometer", id, "delete", nil); err != nil {
		return err
	}
	return tx.Commit()
}

// DeleteFluidReading удаляет ошибочный замер/долив.
func (s *Store) DeleteFluidReading(ctx context.Context, id int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var vehicleID int64
	if err := tx.QueryRowContext(ctx, `SELECT vehicle_id FROM fluid_readings WHERE id = ?`, id).Scan(&vehicleID); err != nil {
		if err == sql.ErrNoRows {
			return ErrNotFound
		}
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM fluid_readings WHERE id = ?`, id); err != nil {
		return err
	}
	if err := audit(ctx, tx, "fluid", id, "delete", map[string]any{"vehicle_id": vehicleID}); err != nil {
		return err
	}
	return tx.Commit()
}

// ListOdometerReadings — история пробега.
func (s *Store) ListOdometerReadings(ctx context.Context, vehicleID int64) ([]OdometerReading, error) {
	if _, err := s.GetVehicle(ctx, vehicleID); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id, vehicle_id, read_on, km, source, coalesce(note,''), created_at
		FROM odometer_readings WHERE vehicle_id = ? ORDER BY read_on, id`, vehicleID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []OdometerReading{}
	for rows.Next() {
		var r OdometerReading
		if err := rows.Scan(&r.ID, &r.VehicleID, &r.ReadOn, &r.Km, &r.Source, &r.Note, &r.CreatedAt); err != nil {
			return nil, fmt.Errorf("odometer: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
