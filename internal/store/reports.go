package store

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/csv"
	"fmt"
	"strconv"
	"strings"
)

// ExportCSV отдаёт историю визитов одной таблицей под Excel (разделитель ';', BOM).
func (s *Store) ExportCSV(ctx context.Context, vehicleID int64) ([]byte, error) {
	visits, err := s.ListVisits(ctx, vehicleID, VisitFilter{Limit: 1000})
	if err != nil {
		return nil, err
	}

	var buf bytes.Buffer
	buf.WriteString("\ufeff") // BOM: иначе Excel в RU-локали ломает кириллицу
	w := csv.NewWriter(&buf)
	w.Comma = ';'
	if err := w.Write([]string{
		"дата", "пробег", "сервис", "причина", "работы", "запчасти",
		"работы, ₽", "запчасти, ₽", "прочее, ₽", "итого, ₽", "гарантия до",
	}); err != nil {
		return nil, err
	}

	// Собираем снизу вверх: ListVisits отдаёт свежие первыми, в таблице удобнее хронология.
	for i := len(visits) - 1; i >= 0; i-- {
		v := visits[i]
		works, parts, err := s.visitLines(ctx, v.ID)
		if err != nil {
			return nil, err
		}
		odo := ""
		if v.OdometerKm != nil {
			odo = strconv.FormatInt(*v.OdometerKm, 10)
		}
		shop := ""
		if v.Shop != nil {
			shop = v.Shop.Name
		}
		warranty := v.WarrantyUntilDate
		if v.WarrantyUntilKm != nil && warranty != "" {
			warranty = fmt.Sprintf("%s / %d км", warranty, *v.WarrantyUntilKm)
		} else if v.WarrantyUntilKm != nil {
			warranty = fmt.Sprintf("%d км", *v.WarrantyUntilKm)
		}
		if err := w.Write([]string{
			v.VisitedOn, odo, shop, v.Reason, works, parts,
			v.Labor.String(), v.Parts.String(), v.Other.String(), v.Total.String(), warranty,
		}); err != nil {
			return nil, err
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// visitLines склеивает работы и запчасти визита в две строки для CSV.
func (s *Store) visitLines(ctx context.Context, visitID int64) (string, string, error) {
	var works, parts []string

	rows, err := s.db.QueryContext(ctx,
		`SELECT title, labor_cost FROM works WHERE visit_id = ? ORDER BY position, id`, visitID)
	if err != nil {
		return "", "", err
	}
	for rows.Next() {
		var title string
		var cost Money
		if err := rows.Scan(&title, &cost); err != nil {
			rows.Close()
			return "", "", err
		}
		if cost > 0 {
			works = append(works, title+" ("+cost.String()+" ₽)")
		} else {
			works = append(works, title)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return "", "", err
	}

	prows, err := s.db.QueryContext(ctx, `SELECT name, coalesce(brand,''), coalesce(part_number,''),
			qty, unit, unit_price
		FROM parts WHERE visit_id = ? ORDER BY position, id`, visitID)
	if err != nil {
		return "", "", err
	}
	defer prows.Close()
	for prows.Next() {
		var (
			name, brand, number, unit string
			qty                       float64
			price                     Money
		)
		if err := prows.Scan(&name, &brand, &number, &qty, &unit, &price); err != nil {
			return "", "", err
		}
		label := name
		if brand != "" {
			label += " " + brand
		}
		if number != "" {
			label += " (" + number + ")"
		}
		label += " × " + trimQty(qty) + " " + unit
		if price > 0 {
			label += " — " + price.String() + " ₽"
		}
		parts = append(parts, label)
	}
	return strings.Join(works, "; "), strings.Join(parts, "; "), nil
}

func trimQty(q float64) string {
	if q == float64(int64(q)) {
		return strconv.FormatInt(int64(q), 10)
	}
	return strconv.FormatFloat(q, 'f', 2, 64)
}

// Attachment — файл, привязанный к сущности (приходник, фото).
type Attachment struct {
	ID        int64  `json:"id"`
	Entity    string `json:"entity"`
	EntityID  int64  `json:"entity_id"`
	Path      string `json:"path"`
	Mime      string `json:"mime,omitempty"`
	Note      string `json:"note,omitempty"`
	CreatedAt string `json:"created_at"`
}

// AddAttachment привязывает файл (сам файл лежит на диске, в базе — путь).
func (s *Store) AddAttachment(ctx context.Context, entity string, entityID int64, path, mime, note string) (Attachment, error) {
	switch entity {
	case "visit", "part", "vehicle", "deferred":
	default:
		return Attachment{}, invalid("entity: допустимо visit|part|vehicle|deferred")
	}
	if strings.TrimSpace(path) == "" {
		return Attachment{}, invalid("path: обязательное поле")
	}
	res, err := s.db.ExecContext(ctx, `INSERT INTO attachments(entity, entity_id, path, mime, note)
		VALUES (?,?,?,?,?)`, entity, entityID, path, nullStr(mime), nullStr(note))
	if err != nil {
		return Attachment{}, err
	}
	id, _ := res.LastInsertId()
	return Attachment{ID: id, Entity: entity, EntityID: entityID, Path: path, Mime: mime, Note: note}, nil
}

// ListAttachments — файлы сущности.
func (s *Store) ListAttachments(ctx context.Context, entity string, entityID int64) ([]Attachment, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, entity, entity_id, path, coalesce(mime,''),
			coalesce(note,''), created_at
		FROM attachments WHERE entity = ? AND entity_id = ? ORDER BY id`, entity, entityID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Attachment{}
	for rows.Next() {
		var a Attachment
		if err := rows.Scan(&a.ID, &a.Entity, &a.EntityID, &a.Path, &a.Mime, &a.Note, &a.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

var _ = sql.ErrNoRows
