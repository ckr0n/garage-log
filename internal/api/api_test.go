package api_test

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/ckr0n/garage-log/internal/api"
	"github.com/ckr0n/garage-log/internal/db"
	"github.com/ckr0n/garage-log/internal/store"
)

const testToken = "test-token-123"

type env struct {
	t   *testing.T
	srv *httptest.Server
}

func newEnv(t *testing.T) *env {
	t.Helper()
	sqlDB, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { sqlDB.Close() })
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := httptest.NewServer(api.New(store.New(sqlDB), testToken, log).Handler())
	t.Cleanup(srv.Close)
	return &env{t: t, srv: srv}
}

func (e *env) do(method, path, body string, withToken bool) (int, []byte) {
	e.t.Helper()
	var rdr io.Reader
	if body != "" {
		rdr = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, e.srv.URL+path, rdr)
	if err != nil {
		e.t.Fatalf("new request: %v", err)
	}
	if withToken {
		req.Header.Set("Authorization", "Bearer "+testToken)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		e.t.Fatalf("read body: %v", err)
	}
	return resp.StatusCode, data
}

func (e *env) ok(method, path, body string) map[string]any {
	e.t.Helper()
	code, data := e.do(method, path, body, true)
	if code < 200 || code > 299 {
		e.t.Fatalf("%s %s: код %d, тело %s", method, path, code, data)
	}
	return decodeMap(e.t, data)
}

func decodeMap(t *testing.T, data []byte) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("decode %s: %v", data, err)
	}
	return m
}

func num(t *testing.T, m map[string]any, key string) float64 {
	t.Helper()
	v, ok := m[key].(float64)
	if !ok {
		t.Fatalf("поле %q: ожидалось число, получено %#v", key, m[key])
	}
	return v
}

func makeVehicle(t *testing.T, e *env) int64 {
	t.Helper()
	v := e.ok("POST", "/v1/vehicles", `{
		"make":"Opel","model":"Zafira B","year":2007,"vin":"W0L0AHM758G076289",
		"plate":"Х974ЕН96","engine_code":"Z16XEP","engine_cc":1598,"power_kw":77,
		"transmission":"M5 F17","fuel":"petrol"}`)
	id := int64(num(t, v, "id"))
	if v["make"] != "Opel" || v["engine_code"] != "Z16XEP" {
		t.Fatalf("неверный ответ на создание машины: %#v", v)
	}
	return id
}

func TestAuthAndHealth(t *testing.T) {
	e := newEnv(t)
	if code, _ := e.do("GET", "/health", "", false); code != http.StatusOK {
		t.Fatalf("health: %d", code)
	}
	if code, _ := e.do("GET", "/v1/vehicles", "", false); code != http.StatusUnauthorized {
		t.Fatalf("без токена ожидался 401, получено %d", code)
	}
	req, _ := http.NewRequest("GET", e.srv.URL+"/v1/vehicles", nil)
	req.Header.Set("Authorization", "Bearer wrong")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("с неверным токеном ожидался 401, получено %d", resp.StatusCode)
	}
}

func TestVehicleCRUD(t *testing.T) {
	e := newEnv(t)
	id := makeVehicle(t, e)

	got := e.ok("GET", "/v1/vehicles/1", "")
	if got["model"] != "Zafira B" {
		t.Fatalf("модель не совпала: %#v", got)
	}
	if num(t, got, "odometer_km") != 0 {
		t.Fatalf("пробег новой машины должен быть 0")
	}

	list := e.ok("GET", "/v1/vehicles", "")
	if num(t, list, "count") != 1 {
		t.Fatalf("ожидалась одна машина: %#v", list)
	}

	upd := e.ok("PUT", "/v1/vehicles/"+itoa(id), `{"make":"Opel","model":"Zafira B","year":2007,"color":"серебристый","notes":"7 мест"}`)
	if upd["color"] != "серебристый" {
		t.Fatalf("замена не применилась: %#v", upd)
	}

	if code, _ := e.do("GET", "/v1/vehicles/999", "", true); code != http.StatusNotFound {
		t.Fatalf("ожидался 404, получено %d", code)
	}
}

func TestCreateVisitWithNestedLines(t *testing.T) {
	e := newEnv(t)
	makeVehicle(t, e)

	v := e.ok("POST", "/v1/vehicles/1/visits", `{
		"visited_on":"2026-11-15","odometer_km":160000,"shop":"АвтоСервис Тест","reason":"ТО + течь масла",
		"works":[
			{"title":"Замена масла ДВС","labor_cost":1500},
			{"title":"Замена ремня ГРМ","labor_cost":5000,"note":"со снятием"}
		],
		"parts":[
			{"name":"Масло моторное 5W-40","brand":"Mobil","qty":4.5,"unit":"л","unit_price":850.5,"work_index":0},
			{"name":"Фильтр масляный","brand":"Mann","part_number":"W 914/2","qty":1,"unit_price":700}
		]}`)

	if got := num(t, v, "labor"); got != 6500 {
		t.Fatalf("работы: ожидалось 6500, получено %v", got)
	}
	if got := num(t, v, "parts"); got != 4527.25 {
		t.Fatalf("запчасти: ожидалось 4527.25, получено %v", got)
	}
	if got := num(t, v, "total"); got != 11027.25 {
		t.Fatalf("итого: ожидалось 11027.25, получено %v", got)
	}
	shop, _ := v["shop"].(map[string]any)
	if shop == nil || shop["name"] != "АвтоСервис Тест" {
		t.Fatalf("сервис не создан: %#v", v["shop"])
	}
	works, _ := v["works"].([]any)
	if len(works) != 2 {
		t.Fatalf("работ: ожидалось 2, получено %d", len(works))
	}
	parts, _ := v["parts_list"].([]any)
	if len(parts) != 2 {
		t.Fatalf("запчастей: ожидалось 2, получено %d", len(parts))
	}
	firstPart := parts[0].(map[string]any)
	if num(t, firstPart, "sum") != 3827.25 {
		t.Fatalf("сумма строки запчасти: %#v", firstPart)
	}
	if firstPart["work_id"] == nil {
		t.Fatalf("запчасть не привязана к работе: %#v", firstPart)
	}

	// Справочник сервисов и каталог деталей заполнились.
	shops := e.ok("GET", "/v1/shops", "")
	if num(t, shops, "count") != 1 {
		t.Fatalf("сервисов: ожидался 1: %#v", shops)
	}

	// Один визит: ₽/1000 км ещё не считается — интервала нет.
	if sum := e.ok("GET", "/v1/vehicles/1/summary", ""); num(t, sum, "rub_per_1000km") != 0 {
		t.Fatalf("при одном визите ₽/1000 км должен быть 0: %#v", sum["rub_per_1000km"])
	}

	// Пробег из визита попал в текущий.
	veh := e.ok("GET", "/v1/vehicles/1", "")
	if num(t, veh, "odometer_km") != 160000 {
		t.Fatalf("пробег машины: %#v", veh["odometer_km"])
	}
}

func TestSummaryAndRubPer1000(t *testing.T) {
	e := newEnv(t)
	makeVehicle(t, e)

	e.ok("POST", "/v1/vehicles/1/visits", `{"visited_on":"2025-06-01","odometer_km":150000,
		"shop":"Сервис А","works":[{"title":"Замена масла","labor_cost":1000}],
		"parts":[{"name":"Масло","qty":4,"unit_price":800}]}`)
	e.ok("POST", "/v1/vehicles/1/visits", `{"visited_on":"2026-11-15","odometer_km":160000,
		"shop":"Сервис Б","works":[{"title":"Замена масла","labor_cost":1500}],
		"parts":[{"name":"Масло","qty":4,"unit_price":900}]}`)

	s := e.ok("GET", "/v1/vehicles/1/summary", "")
	if num(t, s, "visits") != 2 {
		t.Fatalf("визитов: %#v", s["visits"])
	}
	// 4200 + 5100 = 9300
	if num(t, s, "spent") != 9300 {
		t.Fatalf("траты: %#v", s["spent"])
	}
	if num(t, s, "labor") != 2500 || num(t, s, "parts") != 6800 {
		t.Fatalf("разбивка: %#v", s)
	}
	if num(t, s, "km_tracked") != 10000 {
		t.Fatalf("пробег под наблюдением: %#v", s["km_tracked"])
	}
	if got := num(t, s, "rub_per_1000km"); got != 930 {
		t.Fatalf("₽/1000 км: ожидалось 930, получено %v", got)
	}
	byYear, _ := s["by_year"].([]any)
	if len(byYear) != 2 {
		t.Fatalf("по годам: %#v", s["by_year"])
	}
	if s["last_shop"] != "Сервис Б" {
		t.Fatalf("последний сервис: %#v", s["last_shop"])
	}
}

func TestDueList(t *testing.T) {
	e := newEnv(t)
	makeVehicle(t, e)

	// Правило "масло": 10 тыс. км и 12 месяцев.
	e.ok("POST", "/v1/vehicles/1/rules", `{"title":"Масло ДВС","match_pattern":"масло",
		"interval_km":10000,"interval_months":12,"last_done_on":"2026-01-10","last_km":150000}`)
	e.ok("POST", "/v1/vehicles/1/rules", `{"title":"Тормозная жидкость","interval_months":24,
		"last_done_on":"2020-01-01"}`)

	// Визит с работой "замена масла" должен сдвинуть правило.
	e.ok("POST", "/v1/vehicles/1/visits", `{"visited_on":"2026-11-15","odometer_km":160000,
		"works":[{"title":"Замена масла ДВС и фильтра","labor_cost":1500}]}`)

	due := e.ok("GET", "/v1/vehicles/1/due", "")
	items, _ := due["due"].([]any)
	if len(items) != 2 {
		t.Fatalf("правил: ожидалось 2, получено %d: %#v", len(items), due)
	}
	var oil map[string]any
	for _, it := range items {
		m := it.(map[string]any)
		if m["title"] == "Масло ДВС" {
			oil = m
		}
	}
	if oil == nil {
		t.Fatalf("правило по маслу не найдено: %#v", items)
	}
	if num(t, oil, "last_km") != 160000 {
		t.Fatalf("правило не сдвинулось визитом: %#v", oil)
	}
	if num(t, oil, "due_km") != 170000 {
		t.Fatalf("следующая замена: %#v", oil["due_km"])
	}
	if num(t, oil, "remaining_km") != 10000 {
		t.Fatalf("остаток: %#v", oil["remaining_km"])
	}
	if oil["status"] != "ok" {
		t.Fatalf("статус: %#v", oil["status"])
	}

	// Просроченное правило по календарю.
	var fluid map[string]any
	for _, it := range items {
		m := it.(map[string]any)
		if m["title"] == "Тормозная жидкость" {
			fluid = m
		}
	}
	if fluid["status"] != "overdue" {
		t.Fatalf("статус тормозной жидкости: %#v", fluid)
	}
}

func TestOdometerWarningAndValidation(t *testing.T) {
	e := newEnv(t)
	makeVehicle(t, e)

	e.ok("POST", "/v1/vehicles/1/odometer", `{"read_on":"2026-11-01","km":160500,"note":"щиток"}`)
	res := e.ok("POST", "/v1/vehicles/1/odometer", `{"read_on":"2026-10-01","km":159000}`)
	if res["warning"] == nil || res["warning"] == "" {
		t.Fatalf("ожидалось предупреждение об убывании пробега: %#v", res)
	}
	if num(t, res, "odometer_km") != 160500 {
		t.Fatalf("текущий пробег: %#v", res["odometer_km"])
	}

	if code, _ := e.do("POST", "/v1/vehicles/1/visits", `{"works":[{"title":"Масло"}]}`, true); code != http.StatusBadRequest {
		t.Fatalf("визит без даты: ожидался 400, получено %d", code)
	}
	if code, _ := e.do("POST", "/v1/vehicles/1/visits", `{"visited_on":"2026-11-15",
		"parts":[{"name":"Фильтр","work_index":3}]}`, true); code != http.StatusBadRequest {
		t.Fatalf("битый work_index: ожидался 400, получено %d", code)
	}
	if code, _ := e.do("POST", "/v1/vehicles", `{"make":"Opel"}`, true); code != http.StatusBadRequest {
		t.Fatalf("машина без модели: ожидался 400, получено %d", code)
	}
}

func TestSoftDeleteAndCSV(t *testing.T) {
	e := newEnv(t)
	makeVehicle(t, e)

	v := e.ok("POST", "/v1/vehicles/1/visits", `{"visited_on":"2026-11-15","odometer_km":160000,
		"shop":"АвтоСервис","reason":"ТО","works":[{"title":"Замена масла","labor_cost":1500}],
		"parts":[{"name":"Фильтр масляный","brand":"Mann","part_number":"W 914/2","qty":1,"unit_price":700}]}`)
	visitID := int64(num(t, v, "id"))

	code, csv := e.do("GET", "/v1/vehicles/1/export.csv", "", true)
	if code != http.StatusOK {
		t.Fatalf("csv: код %d", code)
	}
	text := string(csv)
	if !strings.HasPrefix(text, "\ufeff") {
		t.Fatalf("нет BOM для Excel")
	}
	for _, want := range []string{"дата;пробег;сервис", "2026-11-15;160000;АвтоСервис", "Замена масла (1500.00 ₽)"} {
		if !strings.Contains(text, want) {
			t.Fatalf("в CSV нет %q:\n%s", want, text)
		}
	}

	if code, _ := e.do("DELETE", "/v1/visits/"+itoa(visitID), "", true); code != http.StatusOK {
		t.Fatalf("удаление: код %d", code)
	}
	if code, _ := e.do("GET", "/v1/visits/"+itoa(visitID), "", true); code != http.StatusNotFound {
		t.Fatalf("после soft-delete ожидался 404, получено %d", code)
	}
	s := e.ok("GET", "/v1/vehicles/1/summary", "")
	if num(t, s, "visits") != 0 || num(t, s, "spent") != 0 {
		t.Fatalf("удалённый визит попал в сводку: %#v", s)
	}

	// Повторное удаление — 404, а не 500.
	if code, _ := e.do("DELETE", "/v1/visits/"+itoa(visitID), "", true); code != http.StatusNotFound {
		t.Fatalf("повторное удаление: код %d", code)
	}
}

func TestDeferred(t *testing.T) {
	e := newEnv(t)
	makeVehicle(t, e)

	d := e.ok("POST", "/v1/vehicles/1/deferred", `{"title":"Бачок + крышка","symptom":"крышку закусывает",
		"est_cost":4500,"priority":1}`)
	id := itoa(int64(num(t, d, "id")))
	if d["status"] != "open" {
		t.Fatalf("статус: %#v", d["status"])
	}

	list := e.ok("GET", "/v1/vehicles/1/deferred?status=open", "")
	if num(t, list, "count") != 1 {
		t.Fatalf("отложенных: %#v", list)
	}

	patched := e.ok("PATCH", "/v1/deferred/"+id, `{"status":"done"}`)
	if patched["status"] != "done" {
		t.Fatalf("патч не применился: %#v", patched)
	}

	open := e.ok("GET", "/v1/vehicles/1/deferred?status=open", "")
	if num(t, open, "count") != 0 {
		t.Fatalf("закрытая работа осталась в open: %#v", open)
	}

	if code, _ := e.do("PATCH", "/v1/deferred/"+id, `{"status":"странный"}`, true); code != http.StatusBadRequest {
		t.Fatalf("неверный статус: ожидался 400, получено %d", code)
	}
}

func TestPartLife(t *testing.T) {
	e := newEnv(t)
	makeVehicle(t, e)

	e.ok("POST", "/v1/vehicles/1/visits", `{"visited_on":"2024-05-01","odometer_km":140000,
		"parts":[{"name":"Колодки задние","brand":"ATE","qty":1,"unit_price":3000}]}`)
	e.ok("POST", "/v1/vehicles/1/visits", `{"visited_on":"2026-11-15","odometer_km":160000,
		"parts":[{"name":"Колодки задние","brand":"ATE","qty":1,"unit_price":4500}]}`)

	pl := e.ok("GET", "/v1/vehicles/1/parts/life", "")
	items, _ := pl["parts"].([]any)
	if len(items) != 2 {
		t.Fatalf("установок: ожидалось 2, получено %d", len(items))
	}
	first := items[0].(map[string]any)
	if num(t, first, "run_km") != 20000 {
		t.Fatalf("ресурс первой установки: %#v", first)
	}
	if first["next_on"] != "2026-11-15" {
		t.Fatalf("дата следующей замены: %#v", first["next_on"])
	}
	second := items[1].(map[string]any)
	if second["run_km"] != nil {
		t.Fatalf("у последней установки ресурса быть не должно: %#v", second)
	}
}

func TestFluidConsumption(t *testing.T) {
	e := newEnv(t)
	makeVehicle(t, e)

	// Базовая точка: масло залито на ремонте.
	e.ok("POST", "/v1/vehicles/1/fluids", `{"fluid":"engine_oil","checked_on":"2026-11-16",
		"km":163724,"action":"change","amount_ml":4500,"level":"max","note":"после ремонта, 4,5 л"}`)

	// Проверка без долива — уровень на месте.
	e.ok("POST", "/v1/vehicles/1/fluids", `{"checked_on":"2026-11-30","km":167500,"level":"max"}`)

	rep := e.ok("GET", "/v1/vehicles/1/fluids?fluid=engine_oil", "")
	if num(t, rep, "total_topup_ml") != 0 {
		t.Fatalf("доливов быть не должно: %#v", rep["total_topup_ml"])
	}
	if rep["verdict"] == nil || rep["last_level"] != "max" {
		t.Fatalf("нет вердикта или уровня: %#v", rep)
	}

	// Первый долив 300 мл на 167 000, второй 200 мл на 170 000 → 200 мл / 3000 км.
	e.ok("POST", "/v1/vehicles/1/fluids", `{"checked_on":"2026-12-20","km":170000,
		"action":"topup","amount_ml":200,"level":"max"}`)
	e.ok("POST", "/v1/vehicles/1/fluids", `{"checked_on":"2027-02-01","km":173000,
		"action":"topup","amount_ml":250,"level":"max"}`)

	rep = e.ok("GET", "/v1/vehicles/1/fluids?fluid=engine_oil", "")
	intervals, _ := rep["intervals"].([]any)
	if len(intervals) != 1 {
		t.Fatalf("интервалов: ожидался 1, получено %d: %#v", len(intervals), rep["intervals"])
	}
	iv := intervals[0].(map[string]any)
	if num(t, iv, "km") != 3000 {
		t.Fatalf("пробег интервала: %#v", iv)
	}
	if got := num(t, iv, "ml_per_1000km"); got < 83.3 || got > 83.4 {
		t.Fatalf("расход на интервале: ожидалось ~83.3, получено %v", got)
	}
	// 450 мл на (173 000 − 163 724) = 9 276 км → 48,5 мл/1000.
	if num(t, rep, "total_topup_ml") != 450 {
		t.Fatalf("всего долито: %#v", rep["total_topup_ml"])
	}
	if got := num(t, rep, "ml_per_1000km"); got < 48 || got > 49 {
		t.Fatalf("общий расход: %#v", got)
	}
	if rep["verdict"] == nil {
		t.Fatalf("вердикт не посчитан")
	}

	// Долив без количества — ошибка.
	if code, _ := e.do("POST", "/v1/vehicles/1/fluids", `{"checked_on":"2027-03-01","km":174000,"action":"topup"}`, true); code != http.StatusBadRequest {
		t.Fatalf("долив без amount_ml: ожидался 400, получено %d", code)
	}
}

func TestEdits(t *testing.T) {
	e := newEnv(t)
	makeVehicle(t, e)

	v := e.ok("POST", "/v1/vehicles/1/visits", `{"visited_on":"2026-11-16","odometer_km":163724,
		"works":[{"title":"Замена масла ДВС","labor_cost":900}]}`)
	visitID := itoa(int64(num(t, v, "id")))

	// Печатный пробег в счёте оказался неверным — правим шапку визита.
	patched := e.ok("PATCH", "/v1/visits/"+visitID, `{"odometer_km":167500,
		"note":"в счёте напечатан 163 724 — ошибочный, фактический 167 500"}`)
	if num(t, patched, "odometer_km") != 167500 {
		t.Fatalf("пробег визита не поправился: %#v", patched["odometer_km"])
	}
	if num(t, patched, "labor") != 900 {
		t.Fatalf("суммы поехали при правке шапки: %#v", patched["labor"])
	}
	if veh := e.ok("GET", "/v1/vehicles/1", ""); num(t, veh, "odometer_km") != 167500 {
		t.Fatalf("показание одометра от визита не синхронизировалось: %#v", veh["odometer_km"])
	}

	// Правило сдвигается правкой last_km.
	e.ok("POST", "/v1/vehicles/1/rules", `{"title":"Масло ДВС","match_pattern":"масло",
		"interval_km":10000,"last_done_on":"2026-11-16","last_km":163724}`)
	rule := e.ok("PATCH", "/v1/rules/1", `{"last_km":167500}`)
	if num(t, rule, "last_km") != 167500 {
		t.Fatalf("правило не поправилось: %#v", rule["last_km"])
	}
	due := e.ok("GET", "/v1/vehicles/1/due", "")
	items, _ := due["due"].([]any)
	if len(items) != 1 || num(t, items[0].(map[string]any), "due_km") != 177500 {
		t.Fatalf("срок после правки правила: %#v", items)
	}

	// Ошибочный замер жидкости удаляется.
	f := e.ok("POST", "/v1/vehicles/1/fluids", `{"checked_on":"2026-11-16","km":163724,
		"action":"change","amount_ml":4500,"level":"max"}`)
	if code, _ := e.do("DELETE", "/v1/fluids/"+itoa(int64(num(t, f, "id"))), "", true); code != http.StatusOK {
		t.Fatalf("удаление замера: код %d", code)
	}
	rep := e.ok("GET", "/v1/vehicles/1/fluids", "")
	if readings, _ := rep["readings"].([]any); len(readings) != 0 {
		t.Fatalf("замер не удалился: %#v", rep["readings"])
	}
	if code, _ := e.do("DELETE", "/v1/fluids/999", "", true); code != http.StatusNotFound {
		t.Fatalf("удаление несуществующего замера: код %d", code)
	}
}

func TestVisitLines(t *testing.T) {
	e := newEnv(t)
	makeVehicle(t, e)

	v := e.ok("POST", "/v1/vehicles/1/visits", `{"visited_on":"2026-12-02",
		"works":[{"title":"Замок двери — снятие и установка","labor_cost":1400}],
		"parts":[{"name":"Датчик ABS","brand":"GSP","part_number":"9A0361","qty":1,
			"unit_price":1533,"work_index":0}]}`)
	visitID := itoa(int64(num(t, v, "id")))
	workID := itoa(int64(num(t, v["works"].([]any)[0].(map[string]any), "id")))
	partID := itoa(int64(num(t, v["parts_list"].([]any)[0].(map[string]any), "id")))
	if num(t, v, "total") != 2933 {
		t.Fatalf("итог визита: %#v", v["total"])
	}

	// Оказалось, что деталь меняли, а не только снимали — правим название строки,
	// визит при этом не пересоздаётся и id не меняется.
	res := e.ok("PATCH", "/v1/works/"+workID, `{"title":"Замок двери — замена"}`)
	visit := res["visit"].(map[string]any)
	if itoa(int64(num(t, visit, "id"))) != visitID {
		t.Fatalf("визит переехал: %#v", visit["id"])
	}
	if title := visit["works"].([]any)[0].(map[string]any)["title"]; title != "Замок двери — замена" {
		t.Fatalf("название работы не поправилось: %#v", title)
	}
	if num(t, visit, "labor") != 1400 {
		t.Fatalf("сумма работ поехала: %#v", visit["labor"])
	}

	// Досыпаем строку работ: встаёт в конец и сразу попадает в итог.
	res = e.ok("POST", "/v1/visits/"+visitID+"/works", `{"title":"Панель приборов — частичное снятие","labor_cost":3200}`)
	visit = res["visit"].(map[string]any)
	works := visit["works"].([]any)
	if len(works) != 2 {
		t.Fatalf("работ стало %d, ожидалось 2", len(works))
	}
	if num(t, visit, "total") != 6133 {
		t.Fatalf("итог после добавления работы: %#v", visit["total"])
	}

	// Запчасть владельца: своя, б/у, привязана к работе по id.
	res = e.ok("POST", "/v1/visits/"+visitID+"/parts", `{"name":"Замок двери правый передний",
		"qty":1,"unit_price":4350,"work_id":`+workID+`,"note":"б/у, куплена владельцем"}`)
	visit = res["visit"].(map[string]any)
	if num(t, visit, "parts") != 5883 {
		t.Fatalf("сумма запчастей: %#v", visit["parts"])
	}

	// Цена б/у-детали уточнилась — правим строку.
	res = e.ok("PATCH", "/v1/parts/"+partID, `{"unit_price":1600}`)
	visit = res["visit"].(map[string]any)
	if num(t, visit, "parts") != 5950 {
		t.Fatalf("сумма запчастей после правки цены: %#v", visit["parts"])
	}

	// Удаление работы: её запчасти остаются в визите без привязки, и об этом сказано.
	res = e.ok("DELETE", "/v1/works/"+workID, "")
	if num(t, res, "parts_unlinked") != 2 {
		t.Fatalf("отвязанных запчастей: %#v", res["parts_unlinked"])
	}
	visit = res["visit"].(map[string]any)
	if num(t, visit, "labor") != 3200 || num(t, visit, "parts") != 5950 {
		t.Fatalf("итоги после удаления работы: labor %#v parts %#v", visit["labor"], visit["parts"])
	}
	if len(visit["parts_list"].([]any)) != 2 {
		t.Fatalf("запчасть пропала вместе с работой: %#v", visit["parts_list"])
	}

	// Порядок строк задаётся явно; неполный список отвергается.
	var ids []string
	for _, w := range visit["works"].([]any) {
		ids = append(ids, itoa(int64(num(t, w.(map[string]any), "id"))))
	}
	var pids []string
	for _, p := range visit["parts_list"].([]any) {
		pids = append(pids, itoa(int64(num(t, p.(map[string]any), "id"))))
	}
	if code, body := e.do("PUT", "/v1/visits/"+visitID+"/order",
		`{"works":[],"parts":[`+strings.Join(pids, ",")+`]}`, true); code != http.StatusBadRequest {
		t.Fatalf("неполный список работ принят: код %d, тело %s", code, body)
	}
	e.ok("PUT", "/v1/visits/"+visitID+"/order",
		`{"works":[`+strings.Join(reverse(ids), ",")+`],"parts":[`+strings.Join(reverse(pids), ",")+`]}`)

	// Отказы: чужой id, пустое название, нулевое количество, несуществующий сервис.
	if code, _ := e.do("PATCH", "/v1/works/9999", `{"title":"нет такой"}`, true); code != http.StatusNotFound {
		t.Fatalf("правка несуществующей работы: код %d", code)
	}
	if code, _ := e.do("PATCH", "/v1/parts/9999", `{"unit_price":1}`, true); code != http.StatusNotFound {
		t.Fatalf("правка несуществующей запчасти: код %d", code)
	}
	if code, _ := e.do("POST", "/v1/visits/"+visitID+"/works", `{"title":"   "}`, true); code != http.StatusBadRequest {
		t.Fatalf("пустое название работы принято: код %d", code)
	}
	if code, _ := e.do("PATCH", "/v1/parts/"+pids[0], `{"qty":0}`, true); code != http.StatusBadRequest {
		t.Fatalf("нулевое количество принято: код %d", code)
	}
	if code, _ := e.do("PATCH", "/v1/visits/"+visitID, `{"shop_id":999}`, true); code != http.StatusBadRequest {
		t.Fatalf("несуществующий сервис принят: код %d", code)
	}

	// Строка живёт только внутри живого визита: удалили визит — правка строки даёт 404.
	e.ok("DELETE", "/v1/visits/"+visitID, "")
	if code, _ := e.do("PATCH", "/v1/works/"+ids[0], `{"title":"поздно"}`, true); code != http.StatusNotFound {
		t.Fatalf("правка строки удалённого визита: код %d", code)
	}
}

func reverse(in []string) []string {
	out := make([]string, len(in))
	for i, s := range in {
		out[len(in)-1-i] = s
	}
	return out
}

func itoa(n int64) string {
	return strconv.FormatInt(n, 10)
}
