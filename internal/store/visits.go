package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

// Shop — место работ.
type Shop struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	Address   string `json:"address,omitempty"`
	Phone     string `json:"phone,omitempty"`
	INN       string `json:"inn,omitempty"`
	Notes     string `json:"notes,omitempty"`
	CreatedAt string `json:"created_at"`
}

// Work — строка работ в визите.
type Work struct {
	ID        int64  `json:"id"`
	Title     string `json:"title"`
	LaborCost Money  `json:"labor_cost"`
	Note      string `json:"note,omitempty"`
	Position  int64  `json:"position"`
}

// Part — строка запчастей/расходников в визите.
type Part struct {
	ID                int64   `json:"id"`
	WorkID            *int64  `json:"work_id,omitempty"`
	PartID            *int64  `json:"part_id,omitempty"`
	Name              string  `json:"name"`
	Brand             string  `json:"brand,omitempty"`
	PartNumber        string  `json:"part_number,omitempty"`
	OEMNumber         string  `json:"oem_number,omitempty"`
	Qty               float64 `json:"qty"`
	Unit              string  `json:"unit"`
	UnitPrice         Money   `json:"unit_price"`
	Sum               Money   `json:"sum"`
	WarrantyUntilDate string  `json:"warranty_until_date,omitempty"`
	WarrantyUntilKm   *int64  `json:"warranty_until_km,omitempty"`
	Note              string  `json:"note,omitempty"`
	Position          int64   `json:"position"`
}

// Visit — заезд в сервис.
type Visit struct {
	ID                int64  `json:"id"`
	VehicleID         int64  `json:"vehicle_id"`
	VisitedOn         string `json:"visited_on"`
	OdometerKm        *int64 `json:"odometer_km,omitempty"`
	Shop              *Shop  `json:"shop,omitempty"`
	Reason            string `json:"reason,omitempty"`
	Labor             Money  `json:"labor"`
	Parts             Money  `json:"parts"`
	Other             Money  `json:"other"`
	Total             Money  `json:"total"`
	Currency          string `json:"currency"`
	WarrantyUntilDate string `json:"warranty_until_date,omitempty"`
	WarrantyUntilKm   *int64 `json:"warranty_until_km,omitempty"`
	Note              string `json:"note,omitempty"`
	CreatedAt         string `json:"created_at"`
	Works             []Work `json:"works,omitempty"`
	PartsList         []Part `json:"parts_list,omitempty"`
}

// WorkInput — работа на входе.
type WorkInput struct {
	Title     string `json:"title"`
	LaborCost Money  `json:"labor_cost"`
	Note      string `json:"note"`
}

// PartInput — запчасть на входе. WorkIndex ссылается на позицию в works.
type PartInput struct {
	Name              string  `json:"name"`
	Brand             string  `json:"brand"`
	PartNumber        string  `json:"part_number"`
	OEMNumber         string  `json:"oem_number"`
	Qty               float64 `json:"qty"`
	Unit              string  `json:"unit"`
	UnitPrice         Money   `json:"unit_price"`
	WorkIndex         *int    `json:"work_index"`
	WarrantyUntilDate string  `json:"warranty_until_date"`
	WarrantyUntilKm   *int64  `json:"warranty_until_km"`
	Note              string  `json:"note"`
}

// VisitInput — визит на входе API.
type VisitInput struct {
	VisitedOn         string      `json:"visited_on"`
	OdometerKm        *int64      `json:"odometer_km"`
	Shop              string      `json:"shop"`
	ShopID            *int64      `json:"shop_id"`
	ShopKind          string      `json:"shop_kind"`
	Reason            string      `json:"reason"`
	OtherCost         Money       `json:"other_cost"`
	Currency          string      `json:"currency"`
	WarrantyUntilDate string      `json:"warranty_until_date"`
	WarrantyUntilKm   *int64      `json:"warranty_until_km"`
	Note              string      `json:"note"`
	Works             []WorkInput `json:"works"`
	Parts             []PartInput `json:"parts"`
}

func (in VisitInput) validate() error {
	if err := requireDate("visited_on", in.VisitedOn); err != nil {
		return err
	}
	if in.OdometerKm != nil && *in.OdometerKm < 0 {
		return invalid("odometer_km: не может быть отрицательным")
	}
	if in.WarrantyUntilDate != "" && !isDate(in.WarrantyUntilDate) {
		return invalid("warranty_until_date: ожидался формат YYYY-MM-DD")
	}
	for i, w := range in.Works {
		if strings.TrimSpace(w.Title) == "" {
			return invalid("works[%d].title: обязательное поле", i)
		}
		if w.LaborCost < 0 {
			return invalid("works[%d].labor_cost: не может быть отрицательным", i)
		}
	}
	for i, p := range in.Parts {
		if strings.TrimSpace(p.Name) == "" {
			return invalid("parts[%d].name: обязательное поле", i)
		}
		if p.Qty < 0 {
			return invalid("parts[%d].qty: не может быть отрицательным", i)
		}
		if p.UnitPrice < 0 {
			return invalid("parts[%d].unit_price: не может быть отрицательным", i)
		}
		if p.WorkIndex != nil && (*p.WorkIndex < 0 || *p.WorkIndex >= len(in.Works)) {
			return invalid("parts[%d].work_index: нет такой работы", i)
		}
		if p.WarrantyUntilDate != "" && !isDate(p.WarrantyUntilDate) {
			return invalid("parts[%d].warranty_until_date: ожидался формат YYYY-MM-DD", i)
		}
	}
	return nil
}

func ensureShop(ctx context.Context, tx *sql.Tx, name, kind string) (int64, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return 0, invalid("shop: пустое название")
	}
	if kind == "" {
		kind = "service"
	}
	switch kind {
	case "service", "dealer", "tyre", "self", "other":
	default:
		return 0, invalid("shop_kind: допустимо service|dealer|tyre|self|other")
	}
	var id int64
	err := tx.QueryRowContext(ctx,
		`SELECT id FROM shops WHERE lower(name) = lower(?) AND deleted_at IS NULL`, name).Scan(&id)
	if err == nil {
		return id, nil
	}
	if err != sql.ErrNoRows {
		return 0, err
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO shops(name, kind) VALUES (?,?)`, name, kind)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func ensurePartCatalog(ctx context.Context, tx *sql.Tx, p PartInput) (int64, error) {
	var id int64
	err := tx.QueryRowContext(ctx, `SELECT id FROM part_catalog
		WHERE lower(name) = lower(?)
		  AND lower(coalesce(brand,'')) = lower(coalesce(?,''))
		  AND lower(coalesce(part_number,'')) = lower(coalesce(?,''))`,
		strings.TrimSpace(p.Name), p.Brand, p.PartNumber).Scan(&id)
	if err == nil {
		return id, nil
	}
	if err != sql.ErrNoRows {
		return 0, err
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO part_catalog(name, brand, part_number, oem_number)
		VALUES (?,?,?,?)`, strings.TrimSpace(p.Name), nullStr(p.Brand), nullStr(p.PartNumber), nullStr(p.OEMNumber))
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// CreateVisit создаёт визит с работами и запчастями одной транзакцией.
func (s *Store) CreateVisit(ctx context.Context, vehicleID int64, in VisitInput) (Visit, error) {
	if err := in.validate(); err != nil {
		return Visit{}, err
	}
	if _, err := s.GetVehicle(ctx, vehicleID); err != nil {
		return Visit{}, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Visit{}, err
	}
	defer tx.Rollback()

	var shopID any
	if in.ShopID != nil {
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM shops WHERE id=? AND deleted_at IS NULL`, *in.ShopID).Scan(&n); err != nil {
			return Visit{}, err
		}
		if n == 0 {
			return Visit{}, invalid("shop_id %d: сервис не найден", *in.ShopID)
		}
		shopID = *in.ShopID
	} else if strings.TrimSpace(in.Shop) != "" {
		id, err := ensureShop(ctx, tx, in.Shop, in.ShopKind)
		if err != nil {
			return Visit{}, err
		}
		shopID = id
	}

	currency := in.Currency
	if strings.TrimSpace(currency) == "" {
		currency = "RUB"
	}

	res, err := tx.ExecContext(ctx, `INSERT INTO visits
		(vehicle_id, visited_on, odometer_km, shop_id, reason, other_cost, currency,
		 warranty_until_date, warranty_until_km, note)
		VALUES (?,?,?,?,?,?,?,?,?,?)`,
		vehicleID, in.VisitedOn, nullInt(in.OdometerKm), shopID, nullStr(in.Reason),
		int64(in.OtherCost), currency, nullStr(in.WarrantyUntilDate), nullInt(in.WarrantyUntilKm),
		nullStr(in.Note))
	if err != nil {
		return Visit{}, err
	}
	visitID, err := res.LastInsertId()
	if err != nil {
		return Visit{}, err
	}

	workIDs := make([]int64, len(in.Works))
	for i, w := range in.Works {
		r, err := tx.ExecContext(ctx, `INSERT INTO works(visit_id, title, labor_cost, note, position)
			VALUES (?,?,?,?,?)`, visitID, strings.TrimSpace(w.Title), int64(w.LaborCost), nullStr(w.Note), i)
		if err != nil {
			return Visit{}, fmt.Errorf("works[%d]: %w", i, err)
		}
		workIDs[i], _ = r.LastInsertId()
	}

	for i, p := range in.Parts {
		var workRef any
		if p.WorkIndex != nil {
			workRef = workIDs[*p.WorkIndex]
		}
		catalogID, err := ensurePartCatalog(ctx, tx, p)
		if err != nil {
			return Visit{}, fmt.Errorf("parts[%d]: %w", i, err)
		}
		qty := p.Qty
		if qty == 0 {
			qty = 1
		}
		unit := strings.TrimSpace(p.Unit)
		if unit == "" {
			unit = "шт"
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO parts
			(visit_id, work_id, part_id, name, brand, part_number, oem_number, qty, unit,
			 unit_price, warranty_until_date, warranty_until_km, note, position)
			VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			visitID, workRef, catalogID, strings.TrimSpace(p.Name), nullStr(p.Brand),
			nullStr(p.PartNumber), nullStr(p.OEMNumber), qty, unit, int64(p.UnitPrice),
			nullStr(p.WarrantyUntilDate), nullInt(p.WarrantyUntilKm), nullStr(p.Note), i); err != nil {
			return Visit{}, fmt.Errorf("parts[%d]: %w", i, err)
		}
	}

	if in.OdometerKm != nil {
		if _, err := tx.ExecContext(ctx, `INSERT INTO odometer_readings(vehicle_id, read_on, km, source, note)
			VALUES (?,?,?,'visit',?)`, vehicleID, in.VisitedOn, *in.OdometerKm, "визит"); err != nil {
			return Visit{}, err
		}
	}

	// Регламент: если работа совпала с правилом — сдвигаем его отметку «сделано».
	if err := applyRules(ctx, tx, vehicleID, visitID, in.VisitedOn, in.OdometerKm, in.Works); err != nil {
		return Visit{}, err
	}

	if err := audit(ctx, tx, "visit", visitID, "create", in); err != nil {
		return Visit{}, err
	}
	if err := tx.Commit(); err != nil {
		return Visit{}, err
	}
	return s.GetVisit(ctx, visitID)
}

// GetVisit возвращает визит целиком: работы, запчасти, сервис.
func (s *Store) GetVisit(ctx context.Context, id int64) (Visit, error) {
	var (
		v            Visit
		odo          sql.NullInt64
		shopID       sql.NullInt64
		reason       sql.NullString
		currency     sql.NullString
		warrantyDate sql.NullString
		warrantyKm   sql.NullInt64
		note         sql.NullString
	)
	err := s.db.QueryRowContext(ctx, `SELECT t.visit_id, t.vehicle_id, t.visited_on, t.odometer_km, t.shop_id,
			t.currency, t.labor, t.parts, t.other, t.total, v.reason, v.warranty_until_date,
			v.warranty_until_km, v.note, v.created_at
		FROM v_visit_totals t JOIN visits v ON v.id = t.visit_id
		WHERE t.visit_id = ? AND v.deleted_at IS NULL`, id).
		Scan(&v.ID, &v.VehicleID, &v.VisitedOn, &odo, &shopID, &currency, &v.Labor, &v.Parts,
			&v.Other, &v.Total, &reason, &warrantyDate, &warrantyKm, &note, &v.CreatedAt)
	if err != nil {
		if err == sql.ErrNoRows {
			return Visit{}, ErrNotFound
		}
		return Visit{}, err
	}
	v.OdometerKm = intPtr(odo)
	v.Reason = strPtr(reason)
	v.Currency = strPtr(currency)
	v.WarrantyUntilDate = strPtr(warrantyDate)
	v.WarrantyUntilKm = intPtr(warrantyKm)
	v.Note = strPtr(note)

	if shopID.Valid {
		sh, err := s.getShop(ctx, shopID.Int64)
		if err != nil {
			return Visit{}, err
		}
		v.Shop = &sh
	}

	rows, err := s.db.QueryContext(ctx, `SELECT id, title, labor_cost, note, position
		FROM works WHERE visit_id = ? ORDER BY position, id`, id)
	if err != nil {
		return Visit{}, err
	}
	defer rows.Close()
	v.Works = []Work{}
	for rows.Next() {
		var w Work
		var wnote sql.NullString
		if err := rows.Scan(&w.ID, &w.Title, &w.LaborCost, &wnote, &w.Position); err != nil {
			return Visit{}, err
		}
		w.Note = strPtr(wnote)
		v.Works = append(v.Works, w)
	}
	if err := rows.Err(); err != nil {
		return Visit{}, err
	}

	prows, err := s.db.QueryContext(ctx, `SELECT id, work_id, part_id, name, brand, part_number, oem_number,
			qty, unit, unit_price, warranty_until_date, warranty_until_km, note, position
		FROM parts WHERE visit_id = ? ORDER BY position, id`, id)
	if err != nil {
		return Visit{}, err
	}
	defer prows.Close()
	v.PartsList = []Part{}
	for prows.Next() {
		var (
			p             Part
			workID        sql.NullInt64
			partID        sql.NullInt64
			brand         sql.NullString
			partNumber    sql.NullString
			oem           sql.NullString
			warrantyDate2 sql.NullString
			warrantyKm2   sql.NullInt64
			pnote         sql.NullString
		)
		if err := prows.Scan(&p.ID, &workID, &partID, &p.Name, &brand, &partNumber, &oem,
			&p.Qty, &p.Unit, &p.UnitPrice, &warrantyDate2, &warrantyKm2, &pnote, &p.Position); err != nil {
			return Visit{}, err
		}
		p.WorkID = intPtr(workID)
		p.PartID = intPtr(partID)
		p.Brand = strPtr(brand)
		p.PartNumber = strPtr(partNumber)
		p.OEMNumber = strPtr(oem)
		p.WarrantyUntilDate = strPtr(warrantyDate2)
		p.WarrantyUntilKm = intPtr(warrantyKm2)
		p.Note = strPtr(pnote)
		p.Sum = Money(int64(round(float64(p.UnitPrice) * p.Qty)))
		v.PartsList = append(v.PartsList, p)
	}
	return v, prows.Err()
}

func round(f float64) float64 {
	if f < 0 {
		return -round(-f)
	}
	return float64(int64(f + 0.5))
}

// VisitFilter — фильтр списка визитов.
type VisitFilter struct {
	From  string
	To    string
	Limit int
}

// ListVisits возвращает визиты машины без вложенных строк (только суммы).
func (s *Store) ListVisits(ctx context.Context, vehicleID int64, f VisitFilter) ([]Visit, error) {
	if _, err := s.GetVehicle(ctx, vehicleID); err != nil {
		return nil, err
	}
	if f.From != "" && !isDate(f.From) {
		return nil, invalid("from: ожидался формат YYYY-MM-DD")
	}
	if f.To != "" && !isDate(f.To) {
		return nil, invalid("to: ожидался формат YYYY-MM-DD")
	}
	if f.Limit <= 0 || f.Limit > 1000 {
		f.Limit = 200
	}
	q := `SELECT t.visit_id, t.vehicle_id, t.visited_on, t.odometer_km, t.shop_id, t.currency,
			t.labor, t.parts, t.other, t.total, v.reason, v.created_at, coalesce(sh.name,'')
		FROM v_visit_totals t
		JOIN visits v ON v.id = t.visit_id
		LEFT JOIN shops sh ON sh.id = t.shop_id
		WHERE t.vehicle_id = ? AND t.deleted_at IS NULL`
	args := []any{vehicleID}
	if f.From != "" {
		q += " AND t.visited_on >= ?"
		args = append(args, f.From)
	}
	if f.To != "" {
		q += " AND t.visited_on <= ?"
		args = append(args, f.To)
	}
	q += " ORDER BY t.visited_on DESC, t.visit_id DESC LIMIT ?"
	args = append(args, f.Limit)

	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []Visit{}
	for rows.Next() {
		var (
			v        Visit
			odo      sql.NullInt64
			shopID   sql.NullInt64
			currency sql.NullString
			reason   sql.NullString
			shopName string
		)
		if err := rows.Scan(&v.ID, &v.VehicleID, &v.VisitedOn, &odo, &shopID, &currency,
			&v.Labor, &v.Parts, &v.Other, &v.Total, &reason, &v.CreatedAt, &shopName); err != nil {
			return nil, err
		}
		v.OdometerKm = intPtr(odo)
		v.Currency = strPtr(currency)
		v.Reason = strPtr(reason)
		if shopID.Valid {
			v.Shop = &Shop{ID: shopID.Int64, Name: shopName}
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// DeleteVisit помечает визит удалённым (история не исчезает физически).
func (s *Store) DeleteVisit(ctx context.Context, id int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `UPDATE visits
		SET deleted_at = strftime('%Y-%m-%dT%H:%M:%fZ','now'),
		    updated_at = strftime('%Y-%m-%dT%H:%M:%fZ','now')
		WHERE id = ? AND deleted_at IS NULL`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	if err := audit(ctx, tx, "visit", id, "delete", nil); err != nil {
		return err
	}
	return tx.Commit()
}

// ListShops возвращает справочник сервисов.
func (s *Store) ListShops(ctx context.Context) ([]Shop, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, name, kind, coalesce(address,''), coalesce(phone,''),
			coalesce(inn,''), coalesce(notes,''), created_at
		FROM shops WHERE deleted_at IS NULL ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Shop{}
	for rows.Next() {
		var sh Shop
		if err := rows.Scan(&sh.ID, &sh.Name, &sh.Kind, &sh.Address, &sh.Phone, &sh.INN, &sh.Notes, &sh.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, sh)
	}
	return out, rows.Err()
}

// CreateShop добавляет сервис в справочник.
func (s *Store) CreateShop(ctx context.Context, name, kind, address, phone, inn string) (Shop, error) {
	if strings.TrimSpace(name) == "" {
		return Shop{}, invalid("name: обязательное поле")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Shop{}, err
	}
	defer tx.Rollback()
	id, err := ensureShop(ctx, tx, name, kind)
	if err != nil {
		return Shop{}, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE shops SET
			address = coalesce(nullif(?,''), address),
			phone   = coalesce(nullif(?,''), phone),
			inn     = coalesce(nullif(?,''), inn)
		WHERE id = ?`, strings.TrimSpace(address), strings.TrimSpace(phone), strings.TrimSpace(inn), id); err != nil {
		return Shop{}, err
	}
	if err := audit(ctx, tx, "shop", id, "create", map[string]any{"name": name}); err != nil {
		return Shop{}, err
	}
	if err := tx.Commit(); err != nil {
		return Shop{}, err
	}
	return s.getShop(ctx, id)
}

func (s *Store) getShop(ctx context.Context, id int64) (Shop, error) {
	var sh Shop
	err := s.db.QueryRowContext(ctx, `SELECT id, name, kind, coalesce(address,''), coalesce(phone,''),
			coalesce(inn,''), coalesce(notes,''), created_at
		FROM shops WHERE id = ? AND deleted_at IS NULL`, id).
		Scan(&sh.ID, &sh.Name, &sh.Kind, &sh.Address, &sh.Phone, &sh.INN, &sh.Notes, &sh.CreatedAt)
	if err == sql.ErrNoRows {
		return sh, ErrNotFound
	}
	return sh, err
}

// russianStem грубо отрезает окончание, чтобы «масло» находило «масла» и «маслу»:
// названия работ пишутся в разных падежах, а правило должно срабатывать всегда.
func russianStem(pattern string) string {
	p := strings.ToLower(strings.TrimSpace(pattern))
	r := []rune(p)
	if len(r) >= 5 {
		switch r[len(r)-1] {
		case 'а', 'я', 'о', 'е', 'и', 'ы', 'у', 'ю', 'ь', 'й':
			r = r[:len(r)-1]
		}
	}
	return string(r)
}

// applyRules сдвигает правила регламента, если в визите есть совпавшая работа.
func applyRules(ctx context.Context, tx *sql.Tx, vehicleID, visitID int64, visitedOn string, km *int64, works []WorkInput) error {
	rows, err := tx.QueryContext(ctx, `SELECT id, match_pattern FROM maintenance_rules
		WHERE vehicle_id = ? AND active = 1 AND match_pattern IS NOT NULL AND match_pattern <> ''`, vehicleID)
	if err != nil {
		return err
	}
	type ruleRef struct {
		id   int64
		stem string
	}
	var refs []ruleRef
	for rows.Next() {
		var (
			id  int64
			pat string
		)
		if err := rows.Scan(&id, &pat); err != nil {
			rows.Close()
			return err
		}
		refs = append(refs, ruleRef{id: id, stem: russianStem(pat)})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	for _, ref := range refs {
		if ref.stem == "" {
			continue
		}
		for _, w := range works {
			if !strings.Contains(strings.ToLower(w.Title), ref.stem) {
				continue
			}
			if _, err := tx.ExecContext(ctx, `UPDATE maintenance_rules SET
					last_visit_id = ?, last_done_on = ?, last_km = coalesce(?, last_km)
				WHERE id = ?`, visitID, visitedOn, nullInt(km), ref.id); err != nil {
				return err
			}
			break
		}
	}
	return nil
}
