package store

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"
)

// Строки визита (работы и запчасти) правятся по одной. Удаление физическое:
// строки ремонта не сущности с историей, снимок удалённой строки уходит в audit.
// Итоги после правки считают вьюхи заново, поэтому сумм в коде не пересчитываем.

// LineResult — ответ на операцию со строкой: визит целиком после правки и число
// запчастей, оставшихся без работы (актуально при удалении работы).
type LineResult struct {
	Visit         Visit `json:"visit"`
	PartsUnlinked int   `json:"parts_unlinked"`
}

// WorkPatch — правка строки работ.
type WorkPatch struct {
	Title     *string `json:"title"`
	LaborCost *Money  `json:"labor_cost"`
	Note      *string `json:"note"`
	Position  *int64  `json:"position"`
}

// PartLineInput — новая строка запчастей в уже существующем визите.
type PartLineInput struct {
	Name              string  `json:"name"`
	Brand             string  `json:"brand"`
	PartNumber        string  `json:"part_number"`
	OEMNumber         string  `json:"oem_number"`
	Qty               float64 `json:"qty"`
	Unit              string  `json:"unit"`
	UnitPrice         Money   `json:"unit_price"`
	WorkID            *int64  `json:"work_id"`
	WarrantyUntilDate string  `json:"warranty_until_date"`
	WarrantyUntilKm   *int64  `json:"warranty_until_km"`
	Note              string  `json:"note"`
	Position          *int64  `json:"position"`
}

// PartPatch — правка строки запчастей. work_id = 0 отвязывает строку от работы.
type PartPatch struct {
	Name              *string  `json:"name"`
	Brand             *string  `json:"brand"`
	PartNumber        *string  `json:"part_number"`
	OEMNumber         *string  `json:"oem_number"`
	Qty               *float64 `json:"qty"`
	Unit              *string  `json:"unit"`
	UnitPrice         *Money   `json:"unit_price"`
	WorkID            *int64   `json:"work_id"`
	WarrantyUntilDate *string  `json:"warranty_until_date"`
	WarrantyUntilKm   *int64   `json:"warranty_until_km"`
	Note              *string  `json:"note"`
	Position          *int64   `json:"position"`
}

// OrderInput — новый порядок строк визита: полные списки id.
type OrderInput struct {
	Works []int64 `json:"works"`
	Parts []int64 `json:"parts"`
}

// visitHead — то, что нужно знать о визите для вставки строки.
type visitHead struct {
	vehicleID int64
	visitedOn string
	km        *int64
}

func (s *Store) visitHead(ctx context.Context, tx *sql.Tx, visitID int64) (visitHead, error) {
	var h visitHead
	var odo sql.NullInt64
	err := tx.QueryRowContext(ctx, `SELECT vehicle_id, visited_on, odometer_km
		FROM visits WHERE id = ? AND deleted_at IS NULL`, visitID).
		Scan(&h.vehicleID, &h.visitedOn, &odo)
	if err == sql.ErrNoRows {
		return h, ErrNotFound
	}
	if err != nil {
		return h, err
	}
	h.km = intPtr(odo)
	return h, nil
}

// lineVisitID находит живой визит, которому принадлежит строка.
// Таблица — внутренняя константа, подстановки извне сюда не попадают.
func lineVisitID(ctx context.Context, tx *sql.Tx, table string, id int64) (int64, error) {
	var visitID int64
	err := tx.QueryRowContext(ctx, `SELECT l.visit_id FROM `+table+` l
		JOIN visits v ON v.id = l.visit_id
		WHERE l.id = ? AND v.deleted_at IS NULL`, id).Scan(&visitID)
	if err == sql.ErrNoRows {
		return 0, ErrNotFound
	}
	return visitID, err
}

func checkWorkInVisit(ctx context.Context, tx *sql.Tx, visitID, workID int64) error {
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM works WHERE id = ? AND visit_id = ?`,
		workID, visitID).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return invalid("work_id %d: такой работы в этом визите нет", workID)
	}
	return nil
}

// AddWork добавляет строку работ.
func (s *Store) AddWork(ctx context.Context, visitID int64, in WorkInput) (LineResult, error) {
	title := strings.TrimSpace(in.Title)
	if title == "" {
		return LineResult{}, invalid("title: обязательное поле")
	}
	if in.LaborCost < 0 {
		return LineResult{}, invalid("labor_cost: не может быть отрицательным")
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return LineResult{}, err
	}
	defer tx.Rollback()

	h, err := s.visitHead(ctx, tx, visitID)
	if err != nil {
		return LineResult{}, err
	}

	var pos int64
	if err := tx.QueryRowContext(ctx,
		`SELECT coalesce(max(position), -1) + 1 FROM works WHERE visit_id = ?`, visitID).Scan(&pos); err != nil {
		return LineResult{}, err
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO works(visit_id, title, labor_cost, note, position)
		VALUES (?,?,?,?,?)`, visitID, title, int64(in.LaborCost), nullStr(in.Note), pos)
	if err != nil {
		return LineResult{}, err
	}
	workID, _ := res.LastInsertId()

	// Добавленная работа могла попасть под правило регламента — сдвигаем отметку «сделано».
	if err := applyRules(ctx, tx, h.vehicleID, visitID, h.visitedOn, h.km, []WorkInput{{Title: title}}); err != nil {
		return LineResult{}, err
	}
	if err := audit(ctx, tx, "work", workID, "create", in); err != nil {
		return LineResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return LineResult{}, err
	}
	v, err := s.GetVisit(ctx, visitID)
	return LineResult{Visit: v}, err
}

// PatchWork правит строку работ. Работы нет в живом визите — 404.
func (s *Store) PatchWork(ctx context.Context, id int64, p WorkPatch) (LineResult, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return LineResult{}, err
	}
	defer tx.Rollback()

	visitID, err := lineVisitID(ctx, tx, "works", id)
	if err != nil {
		return LineResult{}, err
	}

	sets := []string{}
	args := []any{}
	if p.Title != nil {
		title := strings.TrimSpace(*p.Title)
		if title == "" {
			return LineResult{}, invalid("title: не может быть пустым")
		}
		sets = append(sets, "title = ?")
		args = append(args, title)
	}
	if p.LaborCost != nil {
		if *p.LaborCost < 0 {
			return LineResult{}, invalid("labor_cost: не может быть отрицательным")
		}
		sets = append(sets, "labor_cost = ?")
		args = append(args, int64(*p.LaborCost))
	}
	if p.Note != nil {
		sets = append(sets, "note = ?")
		args = append(args, nullStr(*p.Note))
	}
	if p.Position != nil {
		if *p.Position < 0 {
			return LineResult{}, invalid("position: не может быть отрицательной")
		}
		sets = append(sets, "position = ?")
		args = append(args, *p.Position)
	}
	if len(sets) == 0 {
		return LineResult{}, invalid("нечего менять: передай хотя бы одно поле")
	}

	args = append(args, id)
	if _, err := tx.ExecContext(ctx, `UPDATE works SET `+strings.Join(sets, ", ")+` WHERE id = ?`, args...); err != nil {
		return LineResult{}, err
	}
	if err := audit(ctx, tx, "work", id, "update", p); err != nil {
		return LineResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return LineResult{}, err
	}
	v, err := s.GetVisit(ctx, visitID)
	return LineResult{Visit: v}, err
}

// DeleteWork удаляет строку работ. Запчасти, привязанные к ней, остаются в визите
// без работы (work_id → NULL) — сколько их, говорим в ответе.
func (s *Store) DeleteWork(ctx context.Context, id int64) (LineResult, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return LineResult{}, err
	}
	defer tx.Rollback()

	visitID, err := lineVisitID(ctx, tx, "works", id)
	if err != nil {
		return LineResult{}, err
	}

	// Снимок строки: после удаления восстановить её неоткуда, а audit должен помнить.
	var (
		title string
		labor int64
		note  sql.NullString
		pos   int64
	)
	if err := tx.QueryRowContext(ctx, `SELECT title, labor_cost, note, position FROM works WHERE id = ?`, id).
		Scan(&title, &labor, &note, &pos); err != nil {
		return LineResult{}, err
	}
	var unlinked int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM parts WHERE work_id = ?`, id).Scan(&unlinked); err != nil {
		return LineResult{}, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM works WHERE id = ?`, id); err != nil {
		return LineResult{}, err
	}
	snapshot := map[string]any{
		"title": title, "labor_cost": Money(labor).Rubles(), "note": strPtr(note),
		"position": pos, "parts_unlinked": unlinked,
	}
	if err := audit(ctx, tx, "work", id, "delete", snapshot); err != nil {
		return LineResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return LineResult{}, err
	}
	v, err := s.GetVisit(ctx, visitID)
	return LineResult{Visit: v, PartsUnlinked: unlinked}, err
}

// AddPart добавляет строку запчастей. Справочник деталей пополняется тем же ключом,
// что и при создании визита, — иначе /parts/life перестанет видеть деталь.
func (s *Store) AddPart(ctx context.Context, visitID int64, in PartLineInput) (LineResult, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return LineResult{}, invalid("name: обязательное поле")
	}
	if in.Qty < 0 {
		return LineResult{}, invalid("qty: не может быть отрицательным")
	}
	if in.UnitPrice < 0 {
		return LineResult{}, invalid("unit_price: не может быть отрицательным")
	}
	if in.WarrantyUntilDate != "" && !isDate(in.WarrantyUntilDate) {
		return LineResult{}, invalid("warranty_until_date: ожидался формат YYYY-MM-DD")
	}
	qty := in.Qty
	if qty == 0 {
		qty = 1
	}
	unit := strings.TrimSpace(in.Unit)
	if unit == "" {
		unit = "шт"
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return LineResult{}, err
	}
	defer tx.Rollback()

	if _, err := s.visitHead(ctx, tx, visitID); err != nil {
		return LineResult{}, err
	}
	var workRef any
	if in.WorkID != nil {
		if err := checkWorkInVisit(ctx, tx, visitID, *in.WorkID); err != nil {
			return LineResult{}, err
		}
		workRef = *in.WorkID
	}

	catalogID, err := ensurePartCatalog(ctx, tx, PartInput{
		Name: name, Brand: in.Brand, PartNumber: in.PartNumber, OEMNumber: in.OEMNumber,
	})
	if err != nil {
		return LineResult{}, err
	}

	pos := int64(-1)
	if in.Position != nil {
		pos = *in.Position
	} else if err := tx.QueryRowContext(ctx,
		`SELECT coalesce(max(position), -1) + 1 FROM parts WHERE visit_id = ?`, visitID).Scan(&pos); err != nil {
		return LineResult{}, err
	}

	res, err := tx.ExecContext(ctx, `INSERT INTO parts
		(visit_id, work_id, part_id, name, brand, part_number, oem_number, qty, unit,
		 unit_price, warranty_until_date, warranty_until_km, note, position)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		visitID, workRef, catalogID, name, nullStr(in.Brand), nullStr(in.PartNumber),
		nullStr(in.OEMNumber), qty, unit, int64(in.UnitPrice),
		nullStr(in.WarrantyUntilDate), nullInt(in.WarrantyUntilKm), nullStr(in.Note), pos)
	if err != nil {
		return LineResult{}, err
	}
	partID, _ := res.LastInsertId()

	if err := audit(ctx, tx, "part", partID, "create", in); err != nil {
		return LineResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return LineResult{}, err
	}
	v, err := s.GetVisit(ctx, visitID)
	return LineResult{Visit: v}, err
}

// PatchPart правит строку запчастей. work_id = 0 отвязывает от работы.
func (s *Store) PatchPart(ctx context.Context, id int64, p PartPatch) (LineResult, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return LineResult{}, err
	}
	defer tx.Rollback()

	visitID, err := lineVisitID(ctx, tx, "parts", id)
	if err != nil {
		return LineResult{}, err
	}

	sets := []string{}
	args := []any{}
	recatalog := false
	catalog := PartInput{}
	if p.Name != nil {
		recatalog = true
		catalog.Name = strings.TrimSpace(*p.Name)
		if catalog.Name == "" {
			return LineResult{}, invalid("name: не может быть пустым")
		}
		sets = append(sets, "name = ?")
		args = append(args, catalog.Name)
	}
	if p.Brand != nil {
		recatalog = true
		catalog.Brand = *p.Brand
		sets = append(sets, "brand = ?")
		args = append(args, nullStr(*p.Brand))
	}
	if p.PartNumber != nil {
		recatalog = true
		catalog.PartNumber = *p.PartNumber
		sets = append(sets, "part_number = ?")
		args = append(args, nullStr(*p.PartNumber))
	}
	if p.OEMNumber != nil {
		recatalog = true
		catalog.OEMNumber = *p.OEMNumber
		sets = append(sets, "oem_number = ?")
		args = append(args, nullStr(*p.OEMNumber))
	}
	if p.Qty != nil {
		if *p.Qty <= 0 {
			return LineResult{}, invalid("qty: должно быть больше нуля — строку с нулём надо удалять, а не обнулять")
		}
		sets = append(sets, "qty = ?")
		args = append(args, *p.Qty)
	}
	if p.Unit != nil {
		unit := strings.TrimSpace(*p.Unit)
		if unit == "" {
			unit = "шт"
		}
		sets = append(sets, "unit = ?")
		args = append(args, unit)
	}
	if p.UnitPrice != nil {
		if *p.UnitPrice < 0 {
			return LineResult{}, invalid("unit_price: не может быть отрицательным")
		}
		sets = append(sets, "unit_price = ?")
		args = append(args, int64(*p.UnitPrice))
	}
	if p.WorkID != nil {
		if *p.WorkID == 0 {
			sets = append(sets, "work_id = ?")
			args = append(args, nil)
		} else {
			if err := checkWorkInVisit(ctx, tx, visitID, *p.WorkID); err != nil {
				return LineResult{}, err
			}
			sets = append(sets, "work_id = ?")
			args = append(args, *p.WorkID)
		}
	}
	if p.WarrantyUntilDate != nil {
		if *p.WarrantyUntilDate != "" && !isDate(*p.WarrantyUntilDate) {
			return LineResult{}, invalid("warranty_until_date: ожидался формат YYYY-MM-DD")
		}
		sets = append(sets, "warranty_until_date = ?")
		args = append(args, nullStr(*p.WarrantyUntilDate))
	}
	if p.WarrantyUntilKm != nil {
		sets = append(sets, "warranty_until_km = ?")
		args = append(args, *p.WarrantyUntilKm)
	}
	if p.Note != nil {
		sets = append(sets, "note = ?")
		args = append(args, nullStr(*p.Note))
	}
	if p.Position != nil {
		if *p.Position < 0 {
			return LineResult{}, invalid("position: не может быть отрицательной")
		}
		sets = append(sets, "position = ?")
		args = append(args, *p.Position)
	}
	if len(sets) == 0 {
		return LineResult{}, invalid("нечего менять: передай хотя бы одно поле")
	}

	// Ключ справочника зависит от названия, бренда и артикула: сменили их — пересобрать ссылку.
	if recatalog {
		var (
			oldName, oldBrand, oldNumber, oldOEM sql.NullString
		)
		if err := tx.QueryRowContext(ctx, `SELECT name, brand, part_number, oem_number FROM parts WHERE id = ?`, id).
			Scan(&oldName, &oldBrand, &oldNumber, &oldOEM); err != nil {
			return LineResult{}, err
		}
		if catalog.Name == "" {
			catalog.Name = oldName.String
		}
		if p.Brand == nil {
			catalog.Brand = oldBrand.String
		}
		if p.PartNumber == nil {
			catalog.PartNumber = oldNumber.String
		}
		if p.OEMNumber == nil {
			catalog.OEMNumber = oldOEM.String
		}
		catalogID, err := ensurePartCatalog(ctx, tx, catalog)
		if err != nil {
			return LineResult{}, err
		}
		sets = append(sets, "part_id = ?")
		args = append(args, catalogID)
	}

	args = append(args, id)
	if _, err := tx.ExecContext(ctx, `UPDATE parts SET `+strings.Join(sets, ", ")+` WHERE id = ?`, args...); err != nil {
		return LineResult{}, err
	}
	if err := audit(ctx, tx, "part", id, "update", p); err != nil {
		return LineResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return LineResult{}, err
	}
	v, err := s.GetVisit(ctx, visitID)
	return LineResult{Visit: v}, err
}

// DeletePart удаляет строку запчастей, оставляя снимок в audit.
func (s *Store) DeletePart(ctx context.Context, id int64) (LineResult, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return LineResult{}, err
	}
	defer tx.Rollback()

	visitID, err := lineVisitID(ctx, tx, "parts", id)
	if err != nil {
		return LineResult{}, err
	}

	var (
		name      string
		qty       float64
		unitPrice int64
		pos       int64
	)
	if err := tx.QueryRowContext(ctx, `SELECT name, qty, unit_price, position FROM parts WHERE id = ?`, id).
		Scan(&name, &qty, &unitPrice, &pos); err != nil {
		return LineResult{}, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM parts WHERE id = ?`, id); err != nil {
		return LineResult{}, err
	}
	snapshot := map[string]any{
		"name": name, "qty": qty, "unit_price": Money(unitPrice).Rubles(), "position": pos,
	}
	if err := audit(ctx, tx, "part", id, "delete", snapshot); err != nil {
		return LineResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return LineResult{}, err
	}
	v, err := s.GetVisit(ctx, visitID)
	return LineResult{Visit: v}, err
}

// ReorderVisit расставляет строки в заданном порядке. Списки должны совпадать
// с содержимым визита: иначе ошибочный list молча спрятал бы строку.
func (s *Store) ReorderVisit(ctx context.Context, visitID int64, in OrderInput) (LineResult, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return LineResult{}, err
	}
	defer tx.Rollback()

	if _, err := s.visitHead(ctx, tx, visitID); err != nil {
		return LineResult{}, err
	}

	works, err := lineIDs(ctx, tx, "works", visitID)
	if err != nil {
		return LineResult{}, err
	}
	parts, err := lineIDs(ctx, tx, "parts", visitID)
	if err != nil {
		return LineResult{}, err
	}
	if msg := diffIDs("works", in.Works, works); msg != "" {
		return LineResult{}, invalid("%s", msg)
	}
	if msg := diffIDs("parts", in.Parts, parts); msg != "" {
		return LineResult{}, invalid("%s", msg)
	}

	for i, id := range in.Works {
		if _, err := tx.ExecContext(ctx, `UPDATE works SET position = ? WHERE id = ?`, i, id); err != nil {
			return LineResult{}, err
		}
	}
	for i, id := range in.Parts {
		if _, err := tx.ExecContext(ctx, `UPDATE parts SET position = ? WHERE id = ?`, i, id); err != nil {
			return LineResult{}, err
		}
	}
	if err := audit(ctx, tx, "visit", visitID, "update", map[string]any{"order": in}); err != nil {
		return LineResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return LineResult{}, err
	}
	v, err := s.GetVisit(ctx, visitID)
	return LineResult{Visit: v}, err
}

func lineIDs(ctx context.Context, tx *sql.Tx, table string, visitID int64) ([]int64, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id FROM `+table+` WHERE visit_id = ? ORDER BY position, id`, visitID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// diffIDs описывает расхождение присланного списка с содержимым визита.
// Пустая строка — списки совпадают.
func diffIDs(field string, got, want []int64) string {
	wantSet := map[int64]bool{}
	for _, id := range want {
		wantSet[id] = true
	}
	gotSet := map[int64]bool{}
	extra := []int64{}
	dup := false
	for _, id := range got {
		if gotSet[id] {
			dup = true
		}
		gotSet[id] = true
		if !wantSet[id] {
			extra = append(extra, id)
		}
	}
	missing := []int64{}
	for _, id := range want {
		if !gotSet[id] {
			missing = append(missing, id)
		}
	}
	if len(extra) == 0 && len(missing) == 0 && !dup {
		return ""
	}
	var parts []string
	if dup {
		parts = append(parts, "есть повторы")
	}
	if len(extra) > 0 {
		sort.Slice(extra, func(i, j int) bool { return extra[i] < extra[j] })
		parts = append(parts, fmt.Sprintf("лишние: %v", extra))
	}
	if len(missing) > 0 {
		sort.Slice(missing, func(i, j int) bool { return missing[i] < missing[j] })
		parts = append(parts, fmt.Sprintf("не хватает: %v", missing))
	}
	return fmt.Sprintf("%s: список не совпадает с содержимым визита (%s)", field, strings.Join(parts, "; "))
}
