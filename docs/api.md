# API

Базовый префикс — `/v1`. Авторизация: `Authorization: Bearer <токен>` на всех
ручках, кроме `GET /health`. Тело — JSON, лимит 1 МиБ.

Деньги в JSON — **рубли** числом (`1500`, `850.5`), в базе — копейки `INTEGER`.
Даты — `YYYY-MM-DD`, время — ISO-8601 UTC.

Ошибки:

```json
{"error": "visited_on: обязательное поле (YYYY-MM-DD)"}
```

| Код | Когда |
|---|---|
| 400 | не прошла валидация или кривой JSON |
| 401 | нет/неверный токен |
| 404 | запись не найдена (или помечена удалённой) |
| 500 | внутренняя ошибка |

---

## Служебное

### `GET /health`

```json
{"status":"ok"}
```

---

## Машины

### `GET /v1/vehicles`

```json
{"vehicles":[{"id":1,"make":"Opel","model":"Zafira B","year":2007,"odometer_km":160000,...}],"count":1}
```

### `POST /v1/vehicles`

```json
{
  "make": "Opel",              // обязательно
  "model": "Zafira B",         // обязательно
  "year": 2007,
  "vin": "W0L0AHM758G076289",
  "plate": "Х974ЕН96",
  "engine_code": "Z16XEP",     // без него запчасти покупаются не те
  "engine_cc": 1598,
  "power_kw": 77,
  "transmission": "M5 F17",
  "fuel": "petrol",
  "color": "серебристый",
  "purchased_on": "2019-04-01",
  "sold_on": null,
  "notes": "7 мест"
}
```

`201 Created` с объектом машины. `odometer_km` считается по показаниям одометра
и визитам, руками его не задают.

### `GET /v1/vehicles/{id}` · `PUT /v1/vehicles/{id}`

`PUT` — полная замена полей (не переданное поле обнуляется, кроме `odometer_km`).

---

## Визиты

### `POST /v1/vehicles/{id}/visits`

Главная ручка: заезд, работы и запчасти одной транзакцией.

```json
{
  "visited_on": "2026-11-15",
  "odometer_km": 160000,
  "shop": "АвтоСервис на Ленина",
  "shop_kind": "service",
  "reason": "течь масла, ТО",
  "other_cost": 0,
  "currency": "RUB",
  "warranty_until_date": "2027-05-15",
  "warranty_until_km": 170000,
  "note": "заказ-наряд №123",
  "works": [
    {"title": "Замена масла ДВС", "labor_cost": 1500},
    {"title": "Замена ремня ГРМ", "labor_cost": 5000, "note": "со снятием"}
  ],
  "parts": [
    {"name": "Масло моторное 5W-40", "brand": "Mobil", "qty": 4.5, "unit": "л",
     "unit_price": 850.5, "work_index": 0},
    {"name": "Фильтр масляный", "brand": "Mann", "part_number": "W 914/2",
     "qty": 1, "unit_price": 700, "work_index": 0}
  ]
}
```

- `shop` — имя сервиса; если такого нет, он создаётся в справочнике. Вместо имени
  можно передать `shop_id`.
- `work_index` — номер работы в массиве `works`, к которой относится запчасть.
- `odometer_km` попутно пишется в историю пробега (источник `visit`).
- Если название работы содержит ключевое слово правила регламента
  (`match_pattern`), правило сдвигается: «сделано такого-то числа на таком-то пробеге».
  Окончания не важны: `масло` находит `масла`, `маслу`.
- Запчасть автоматически попадает в `part_catalog` (ключ: название + бренд + артикул).

Ответ — визит с посчитанными суммами:

```json
{"id":12,"visited_on":"2026-11-15","odometer_km":160000,
 "shop":{"id":3,"name":"АвтоСервис на Ленина","kind":"service"},
 "labor":6500,"parts":4527.25,"other":0,"total":11027.25,
 "works":[...],"parts_list":[...]}
```

### `GET /v1/vehicles/{id}/visits?from=&to=&limit=`

Список без вложенных строк, свежие сверху. `limit` по умолчанию 200, максимум 1000.

### `PATCH /v1/visits/{id}`

Правка шапки визита, не трогая работы и запчасти:

```json
{"odometer_km":167500,"visited_on":"2026-11-16","shop_id":1,"reason":"...","note":"...","other_cost":0,
 "warranty_until_date":"2027-05-15","warranty_until_km":170000}
```

Показание одометра, порождённое этим визитом, правится вместе с ним — фантомной
цифры в истории пробега не остаётся. `shop_id: 0` отвязывает сервис.

Строки работ и запчастей правятся по одной, без пересоздания визита:
`POST /v1/visits/{id}/works`, `PATCH/DELETE /v1/works/{id}`,
`POST /v1/visits/{id}/parts`, `PATCH/DELETE /v1/parts/{id}`,
порядок — `PUT /v1/visits/{id}/order`.

### `POST /v1/visits/{id}/works`

```json
{"title":"Панель приборов — частичное снятие","labor_cost":3200,"note":"..."}
```

Строка встаёт в конец визита. Если название совпало с правилом регламента,
отметка «сделано» сдвигается так же, как при создании визита.

### `PATCH /v1/works/{id}`

```json
{"title":"Замок двери — замена","labor_cost":1400,"note":"...","position":0}
```

### `DELETE /v1/works/{id}`

Удаление работ. Запчасти, привязанные к работе, **остаются в визите** без привязки
(`work_id → NULL`), их сумма никуда не девается; сколько таких — в ответе:

```json
{"visit":{"id":7,"labor":12400,"parts":7033,"total":19433,...},"parts_unlinked":2}
```

### `POST /v1/visits/{id}/parts`

```json
{"name":"Замок двери правый передний","brand":"","part_number":"","qty":1,"unit":"шт",
 "unit_price":4350,"work_id":73,"note":"б/у, куплена владельцем"}
```

`qty` по умолчанию 1. `work_id` — работа того же визита. Название, бренд и артикул
попадают в справочник деталей тем же ключом, что и при создании визита, — поэтому
`/parts/life` видит деталь и в этом случае.

### `PATCH /v1/parts/{id}`

Те же поля плюс гарантия. `work_id: 0` отвязывает запчасть от работы, `qty: 0`
не принимается (нулевую строку удаляют, а не обнуляют). Смена названия, бренда или
артикула пересобирает ссылку на справочник деталей.

### `DELETE /v1/parts/{id}`

Удаление строки запчастей. Ответ — тот же `{"visit":...,"parts_unlinked":0}`.

### `PUT /v1/visits/{id}/order`

```json
{"works":[73,74],"parts":[80,79,78]}
```

Списки должны совпадать с содержимым визита: неполный или с чужими id — 400 с
перечислением лишних и недостающих. Так ошибочный список не спрячет строку молча.

### Удаление строк и audit

Строки удаляются физически, но снимок строки (название, сумма, позиция) уходит
в `audit` с действием `delete`. Итоги после любой правки считают вьюхи заново:
суммы хранятся не в визите, а выводится из строк, поэтому расхождению взяться неоткуда.

### `DELETE /v1/visits/{id}`

`DELETE` — мягкое удаление: запись остаётся в базе с `deleted_at`, из отчётов исчезает.

---

## Отчёты

### `GET /v1/vehicles/{id}/summary`

```json
{
  "vehicle_id": 1, "visits": 3,
  "spent": 48200, "labor": 21000, "parts": 25200, "other": 2000,
  "first_km": 150000, "odometer_km": 160000, "km_tracked": 10000,
  "rub_per_1000km": 4820, "avg_per_visit": 16066.66,
  "first_visit_on": "2025-06-01", "last_visit_on": "2026-11-15",
  "last_shop": "АвтоСервис на Ленина",
  "by_year": [{"year":"2025","visits":1,"labor":1000,"parts":3200,"other":0,"total":4200}]
}
```

`rub_per_1000km` — единственная цифра, по которой видно, когда ремонт начинает
стоить как платёж за новую машину. Считается между первым и текущим визитом:
пока визит один, интервала нет и цифра равна `0`, а не делится на пробег «после».

### `GET /v1/vehicles/{id}/due`

```json
{"due":[{"rule_id":1,"title":"Масло ДВС","interval_km":10000,"interval_months":12,
  "last_done_on":"2026-11-15","last_km":160000,"due_km":170000,"due_on":"2027-11-15",
  "remaining_km":10000,"days_left":365,"status":"ok"}],"count":1}
```

`status`: `ok` · `soon` (осталось ≤20 % интервала или ≤30 дней) · `overdue` ·
`unknown` (нет ни пробега, ни даты последней замены).

### `GET /v1/vehicles/{id}/parts/life`

Установки деталей по порядку и сколько км прошла каждая до следующей такой же:

```json
{"parts":[{"name":"Колодки задние","brand":"ATE","visited_on":"2024-05-01",
  "odometer_km":140000,"run_km":20000,"next_on":"2026-11-15"}],"count":2}
```

### `GET /v1/vehicles/{id}/export.csv`

Одна таблица под Excel: `;` как разделитель, BOM, пробег и суммы по визитам.

---

## Пробег

### `POST /v1/vehicles/{id}/odometer`

```json
{"read_on":"2026-11-01","km":160500,"note":"щиток"}
```

Если `km` меньше уже известного пробега, запись всё равно сохраняется, но в ответе
приходит `warning` — опечатку видно сразу, история не портится.

### `DELETE /v1/odometer/{id}` · `DELETE /v1/fluids/{id}`

Удаление ошибочного показания пробега или замера жидкости (жёсткое, с записью в `audit`).

---

## Жидкости и расход масла

Расход считается не «на глаз», а по доливам: сколько долито между двумя замерами
до одного и того же уровня.

### `POST /v1/vehicles/{id}/fluids`

```json
{"fluid":"engine_oil","checked_on":"2026-11-30","km":167500,"level":"max",
 "action":"check","note":"холодный мотор, ровная площадка, 15 мин после остановки"}
```

- `action`: `check` (просто замер), `topup` (долив, обязателен `amount_ml`),
  `change` (замена — базовая точка).
- `level`: `below_min` · `min` · `mid` · `max`.
- `fluid`: `engine_oil` · `coolant` · `brake` · `transmission` · `washer` · `power_steering`.

### `GET /v1/vehicles/{id}/fluids?fluid=engine_oil`

```json
{"fluid":"engine_oil","total_topup_ml":450,"total_km":9276,"ml_per_1000km":48.5,
 "verdict":"норма (до 200 мл/1000 км)","last_level":"max","last_check_on":"2027-02-01",
 "intervals":[{"from_km":170000,"to_km":173000,"km":3000,"amount_ml":250,"ml_per_1000km":83.3}],
 "readings":[...]}
```

Пороги вердикта: до 200 мл/1000 км — норма; 200–500 — наблюдать и искать течи;
больше 500 — причина не устранена (кольца, маслосъёмные колпачки или течь).
Пока нет ни одного интервала «долив → долив», вердикт — `нет данных`.

## Регламент

### `POST /v1/vehicles/{id}/rules`

```json
{"title":"Масло ДВС","match_pattern":"масло","interval_km":10000,"interval_months":12,
 "last_done_on":"2026-11-15","last_km":160000}
```

Нужен хотя бы один интервал. `match_pattern` — ключевое слово в названии работы;
регистр и окончание не важны.

### `PATCH /v1/rules/{id}`

Правка правила: `title`, `match_pattern`, `interval_km`, `interval_months`,
`last_done_on`, `last_km`, `active`, `note`.

### `GET /v1/vehicles/{id}/rules`

То же, что `/due`, но это справочник правил.

---

## Отложенные работы

### `POST /v1/vehicles/{id}/deferred`

```json
{"title":"Бачок + крышка","symptom":"крышку закусывает","est_cost":4500,"priority":1,
 "found_visit_id":12,"note":"менять одной операцией"}
```

`priority`: `1` — критично (отказ = эвакуатор), `2` — планово, `3` — мелочь.

### `GET /v1/vehicles/{id}/deferred?status=open`

`status`: `open` · `done` · `dropped`, пусто — все. Сортировка: открытые, затем по приоритету.

### `PATCH /v1/deferred/{id}`

```json
{"status":"done","est_cost":5200,"priority":2,"note":"сделано вместе с радиатором"}
```

---

## Сервисы

### `GET /v1/shops` · `POST /v1/shops`

```json
{"name":"АвтоСервис на Ленина","kind":"service","address":"Екатеринбург, Ленина 1",
 "phone":"+7 ...","inn":"6600000000"}
```

`kind`: `service` · `dealer` · `tyre` · `self` · `other`. ИНН пригодится, если
придётся предъявлять гарантию.

---

## Вложения

### `GET|POST /v1/visits/{id}/attachments` · `GET|POST /v1/vehicles/{id}/attachments`

```json
{"path":"/srv/garage-log/files/2026-11-15-naryad.pdf","mime":"application/pdf","note":"заказ-наряд"}
```

В базе хранится путь: файлы живут на диске и попадают в бэкап отдельно от `.db`.

---

## Пример: месяц эксплуатации за один вызов

```bash
T=...; API=http://127.0.0.1:9130
curl -s -H "Authorization: Bearer $T" -X POST $API/v1/vehicles/1/odometer \
  -d '{"read_on":"2026-12-01","km":161200,"note":"после поездки"}'
curl -s -H "Authorization: Bearer $T" $API/v1/vehicles/1/due
curl -s -H "Authorization: Bearer $T" $API/v1/vehicles/1/summary
```
