// Package store — доступ к данным журнала ТО.
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ErrNotFound возвращается, когда запись не найдена (или помечена удалённой).
var ErrNotFound = errors.New("not found")

// ValidationError — ошибка входных данных (HTTP 400).
type ValidationError struct{ Msg string }

func (e *ValidationError) Error() string { return e.Msg }

func invalid(format string, args ...any) error {
	return &ValidationError{Msg: fmt.Sprintf(format, args...)}
}

// Store — обёртка над базой.
type Store struct {
	db  *sql.DB
	now func() time.Time
}

// New создаёт Store.
func New(db *sql.DB) *Store {
	return &Store{db: db, now: func() time.Time { return time.Now().UTC() }}
}

// DB отдаёт соединение (нужно для бэкапа и тестов).
func (s *Store) DB() *sql.DB { return s.db }

func isDate(s string) bool {
	_, err := time.Parse("2006-01-02", s)
	return err == nil
}

func requireDate(field, s string) error {
	if s == "" {
		return invalid("%s: обязательное поле (YYYY-MM-DD)", field)
	}
	if !isDate(s) {
		return invalid("%s: ожидался формат YYYY-MM-DD, получено %q", field, s)
	}
	return nil
}

func audit(ctx context.Context, tx *sql.Tx, entity string, id int64, action string, payload any) error {
	var body []byte
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		body = b
	}
	_, err := tx.ExecContext(ctx,
		`INSERT INTO audit(actor, entity, entity_id, action, payload) VALUES (?,?,?,?,?)`,
		"api", entity, id, action, string(body))
	return err
}

func nullStr(s string) any {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return s
}

func nullInt(p *int64) any {
	if p == nil {
		return nil
	}
	return *p
}

func intPtr(v sql.NullInt64) *int64 {
	if !v.Valid {
		return nil
	}
	n := v.Int64
	return &n
}

func strPtr(v sql.NullString) string {
	if !v.Valid {
		return ""
	}
	return v.String
}
