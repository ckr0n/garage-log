package store

import (
	"database/sql/driver"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Money — деньги в копейках. В базе INTEGER, в JSON — рубли числом.
type Money int64

// Rubles переводит копейки в рубли.
func (m Money) Rubles() float64 { return float64(m) / 100 }

// MarshalJSON отдаёт рубли: 4500 → 4500.00, 4500.5 → 4500.50.
func (m Money) MarshalJSON() ([]byte, error) {
	neg := m < 0
	v := int64(m)
	if neg {
		v = -v
	}
	s := fmt.Sprintf("%d.%02d", v/100, v%100)
	if neg {
		s = "-" + s
	}
	return []byte(s), nil
}

// UnmarshalJSON принимает рубли числом или строкой.
func (m *Money) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(strings.Trim(string(b), `"`))
	if s == "" || s == "null" {
		*m = 0
		return nil
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return fmt.Errorf("money: ожидалось число рублей, получено %q", s)
	}
	*m = Money(math.Round(f * 100))
	return nil
}

// Value для database/sql.
func (m Money) Value() (driver.Value, error) { return int64(m), nil }

// Scan из database/sql.
func (m *Money) Scan(v any) error {
	switch x := v.(type) {
	case nil:
		*m = 0
	case int64:
		*m = Money(x)
	case float64:
		*m = Money(math.Round(x))
	case []byte:
		n, err := strconv.ParseInt(string(x), 10, 64)
		if err != nil {
			return err
		}
		*m = Money(n)
	default:
		return fmt.Errorf("money: неожиданный тип %T", v)
	}
	return nil
}

// String — для CSV и логов.
func (m Money) String() string {
	neg := m < 0
	v := int64(m)
	if neg {
		v = -v
	}
	s := fmt.Sprintf("%d.%02d", v/100, v%100)
	if neg {
		s = "-" + s
	}
	return s
}

// Short — для человекочитаемых отчётов: 4500 ₽, 4500.50 ₽.
func (m Money) Short() string {
	s := m.String()
	s = strings.TrimSuffix(s, ".00")
	return s + " ₽"
}
