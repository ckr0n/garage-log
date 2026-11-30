# garage-log

Журнал технического обслуживания автомобилей: одна SQLite-база и небольшое HTTP API.
Заводится несколько машин, для каждой хранится история заездов — что делали, когда,
на каком пробеге, в каком сервисе, за сколько и какими запчастями.

## Зачем

Чтобы на вопрос «что и когда меняли в этой машине, сколько это стоило и не пора ли
снова» отвечала база, а не память и пачка заказ-нарядов. Вносить записи удобно
агенту или скрипту через API, читать — тем же API, CSV в Excel или `sqlite3` руками.

## Что хранится

| Таблица | Смысл |
|---|---|
| `vehicles` | машины: марка, модель, год, VIN, номер, **код двигателя**, КПП, куплена/продана |
| `odometer_readings` | история пробега: дата, км, источник (щиток / визит / импорт) |
| `shops` | сервисы: название, тип, адрес, телефон, ИНН |
| `visits` | заезд: дата, пробег, сервис, причина, прочее, гарантия |
| `works` | строки работ внутри заезда со своей ценой |
| `parts` | строки запчастей: артикул, бренд, OEM, количество, цена, гарантия |
| `part_catalog` | справочник деталей — чтобы считать ресурс («эти колодки прошли 28 тыс.») |
| `deferred` | найдено, но не сделано: приоритет, оценка цены, статус |
| `maintenance_rules` | регламент: интервал в км/месяцах, привязка к работе по ключевому слову |
| `fluid_readings` | замеры уровня и доливы масла/антифриза — из них считается расход на 1000 км |
| `attachments` | файлы (приходники, фото) — путь на диске |
| `audit` | кто и когда менял записи |

Итоги не дублируются: суммы считаются вьюхами (`v_visit_totals`, `v_vehicle_summary`,
`v_due`, `v_part_life`), деньги везде в копейках `INTEGER`, даты — `YYYY-MM-DD`.

## Сборка и запуск

```bash
make build                 # → bin/garage-log
make test                  # go vet + go test
GARAGE_TOKEN=dev-token ./bin/garage-log -db /tmp/garage.db
```

Флаги и переменные окружения:

| Флаг | Env | По умолчанию |
|---|---|---|
| `-addr` | `GARAGE_ADDR` | `127.0.0.1:9130` |
| `-db` | `GARAGE_DB` | `garage.db` |
| `-token-file` | `GARAGE_TOKEN_FILE` | — |
| `-debug` | `GARAGE_DEBUG=1` | выкл. |

Токен обязателен: без него сервис не поднимается. Он же нужен во всех запросах,
кроме `/health`.

## Быстрый старт

```bash
T=dev-token
curl -s localhost:9130/health
curl -s -H "Authorization: Bearer $T" -X POST localhost:9130/v1/vehicles -d '{
  "make":"Opel","model":"Zafira B","year":2007,"engine_code":"Z16XEP","power_kw":77
}'
curl -s -H "Authorization: Bearer $T" -X POST localhost:9130/v1/vehicles/1/visits -d '{
  "visited_on":"2026-11-15","odometer_km":160000,"shop":"АвтоСервис","reason":"ТО",
  "works":[{"title":"Замена масла ДВС","labor_cost":1500}],
  "parts":[{"name":"Масло моторное 5W-40","brand":"Mobil","qty":4.5,"unit":"л","unit_price":850.5,"work_index":0}]
}'
curl -s -H "Authorization: Bearer $T" localhost:9130/v1/vehicles/1/summary
```

Полное описание ручек — [docs/api.md](docs/api.md), порядок работы агента с журналом —
[docs/agent-playbook.md](docs/agent-playbook.md).

## Развёртывание

```bash
sudo make install          # бинарь в /usr/local/bin, юнит, каталог состояния
sudo make token             # сгенерировать /etc/garage-log/token (0640 root:hermes)
sudo systemctl enable --now garage-log
sudo systemctl enable --now garage-log-backup.timer   # копия раз в сутки в 04:30
```

Сервис слушает только `127.0.0.1`. Наружу — через SSH-туннель или tailscale,
не через открытый порт.

## Резервные копии

```bash
garage-log backup -db /var/lib/garage-log/garage.db -out /var/backups/garage-log -keep 14
```

`VACUUM INTO` даёт консистентную копию на живой базе — файл можно копировать
только так, `cp` на работающей базе ловит середину транзакции.

## Лицензия

MIT.
