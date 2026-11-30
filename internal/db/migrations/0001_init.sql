-- 0001_init.sql — базовая схема журнала ТО.
-- Деньги везде в копейках (INTEGER), даты — ISO-8601 ('YYYY-MM-DD').

CREATE TABLE vehicles (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    make         TEXT NOT NULL,
    model        TEXT NOT NULL,
    year         INTEGER,
    vin          TEXT,
    plate        TEXT,
    engine_code  TEXT,
    engine_cc    INTEGER,
    power_kw     INTEGER,
    transmission TEXT,
    fuel         TEXT,
    color        TEXT,
    purchased_on TEXT,
    sold_on      TEXT,
    notes        TEXT,
    created_at   TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    updated_at   TEXT,
    deleted_at   TEXT
);

CREATE TABLE shops (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    name       TEXT NOT NULL,
    kind       TEXT NOT NULL DEFAULT 'service'
               CHECK (kind IN ('service','dealer','tyre','self','other')),
    address    TEXT,
    phone      TEXT,
    inn        TEXT,
    notes      TEXT,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    deleted_at TEXT
);
CREATE UNIQUE INDEX ux_shops_name ON shops(lower(name)) WHERE deleted_at IS NULL;

CREATE TABLE odometer_readings (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    vehicle_id INTEGER NOT NULL REFERENCES vehicles(id) ON DELETE CASCADE,
    read_on    TEXT NOT NULL,
    km         INTEGER NOT NULL CHECK (km >= 0),
    source     TEXT NOT NULL DEFAULT 'manual'
               CHECK (source IN ('manual','visit','import')),
    note       TEXT,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);
CREATE INDEX ix_odo_vehicle ON odometer_readings(vehicle_id, read_on);

CREATE TABLE visits (
    id                  INTEGER PRIMARY KEY AUTOINCREMENT,
    vehicle_id          INTEGER NOT NULL REFERENCES vehicles(id) ON DELETE CASCADE,
    visited_on          TEXT NOT NULL,
    odometer_km         INTEGER CHECK (odometer_km >= 0),
    shop_id             INTEGER REFERENCES shops(id),
    reason              TEXT,
    other_cost          INTEGER NOT NULL DEFAULT 0,
    currency            TEXT NOT NULL DEFAULT 'RUB',
    warranty_until_date TEXT,
    warranty_until_km   INTEGER,
    note                TEXT,
    created_at          TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    updated_at          TEXT,
    deleted_at          TEXT
);
CREATE INDEX ix_visits_vehicle ON visits(vehicle_id, visited_on DESC);

CREATE TABLE works (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    visit_id   INTEGER NOT NULL REFERENCES visits(id) ON DELETE CASCADE,
    title      TEXT NOT NULL,
    labor_cost INTEGER NOT NULL DEFAULT 0,
    note       TEXT,
    position   INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX ix_works_visit ON works(visit_id);

CREATE TABLE part_catalog (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    name        TEXT NOT NULL,
    category    TEXT,
    brand       TEXT,
    part_number TEXT,
    oem_number  TEXT,
    notes       TEXT,
    created_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);
CREATE UNIQUE INDEX ux_part_catalog
    ON part_catalog(lower(name), lower(coalesce(brand,'')), lower(coalesce(part_number,'')));

CREATE TABLE parts (
    id                  INTEGER PRIMARY KEY AUTOINCREMENT,
    visit_id            INTEGER NOT NULL REFERENCES visits(id) ON DELETE CASCADE,
    work_id             INTEGER REFERENCES works(id) ON DELETE SET NULL,
    part_id             INTEGER REFERENCES part_catalog(id),
    name                TEXT NOT NULL,
    brand               TEXT,
    part_number         TEXT,
    oem_number          TEXT,
    qty                 REAL NOT NULL DEFAULT 1 CHECK (qty > 0),
    unit                TEXT NOT NULL DEFAULT 'шт',
    unit_price          INTEGER NOT NULL DEFAULT 0,
    warranty_until_date TEXT,
    warranty_until_km   INTEGER,
    note                TEXT,
    position            INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX ix_parts_visit ON parts(visit_id);
CREATE INDEX ix_parts_catalog ON parts(part_id);

CREATE TABLE deferred (
    id             INTEGER PRIMARY KEY AUTOINCREMENT,
    vehicle_id     INTEGER NOT NULL REFERENCES vehicles(id) ON DELETE CASCADE,
    found_visit_id INTEGER REFERENCES visits(id) ON DELETE SET NULL,
    title          TEXT NOT NULL,
    symptom        TEXT,
    est_cost       INTEGER,
    priority       INTEGER NOT NULL DEFAULT 2 CHECK (priority BETWEEN 1 AND 3),
    status         TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open','done','dropped')),
    done_visit_id  INTEGER REFERENCES visits(id) ON DELETE SET NULL,
    note           TEXT,
    created_at     TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    updated_at     TEXT
);
CREATE INDEX ix_deferred_vehicle ON deferred(vehicle_id, status);

CREATE TABLE maintenance_rules (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    vehicle_id      INTEGER NOT NULL REFERENCES vehicles(id) ON DELETE CASCADE,
    title           TEXT NOT NULL,
    match_pattern   TEXT,
    interval_km     INTEGER,
    interval_months INTEGER,
    last_visit_id   INTEGER REFERENCES visits(id) ON DELETE SET NULL,
    last_done_on    TEXT,
    last_km         INTEGER,
    active          INTEGER NOT NULL DEFAULT 1,
    note            TEXT,
    created_at      TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);
CREATE INDEX ix_rules_vehicle ON maintenance_rules(vehicle_id, active);

CREATE TABLE attachments (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    entity     TEXT NOT NULL CHECK (entity IN ('visit','part','vehicle','deferred')),
    entity_id  INTEGER NOT NULL,
    path       TEXT NOT NULL,
    sha256     TEXT,
    mime       TEXT,
    note       TEXT,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);
CREATE INDEX ix_attach_entity ON attachments(entity, entity_id);

CREATE TABLE audit (
    id        INTEGER PRIMARY KEY AUTOINCREMENT,
    ts        TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    actor     TEXT NOT NULL DEFAULT 'api',
    entity    TEXT NOT NULL,
    entity_id INTEGER,
    action    TEXT NOT NULL CHECK (action IN ('create','update','delete')),
    payload   TEXT
);
CREATE INDEX ix_audit_entity ON audit(entity, entity_id);

-- Итоги визита: работы + запчасти + прочее.
CREATE VIEW v_visit_totals AS
SELECT v.id                          AS visit_id,
       v.vehicle_id                  AS vehicle_id,
       v.visited_on                  AS visited_on,
       v.odometer_km                 AS odometer_km,
       v.shop_id                     AS shop_id,
       v.currency                    AS currency,
       v.deleted_at                  AS deleted_at,
       CAST(coalesce((SELECT sum(w.labor_cost) FROM works w WHERE w.visit_id = v.id), 0) AS INTEGER) AS labor,
       CAST(coalesce((SELECT sum(round(p.unit_price * p.qty)) FROM parts p WHERE p.visit_id = v.id), 0) AS INTEGER) AS parts,
       CAST(v.other_cost AS INTEGER) AS other,
       CAST(coalesce((SELECT sum(w.labor_cost) FROM works w WHERE w.visit_id = v.id), 0)
          + coalesce((SELECT sum(round(p.unit_price * p.qty)) FROM parts p WHERE p.visit_id = v.id), 0)
          + v.other_cost AS INTEGER) AS total
FROM visits v;

-- Текущий пробег: максимум по показаниям одометра и по визитам.
CREATE VIEW v_vehicle_odometer AS
SELECT v.id AS vehicle_id,
       CAST(max(
           coalesce((SELECT max(r.km) FROM odometer_readings r WHERE r.vehicle_id = v.id), 0),
           coalesce((SELECT max(s.odometer_km) FROM visits s
                      WHERE s.vehicle_id = v.id AND s.deleted_at IS NULL), 0)
       ) AS INTEGER) AS km
FROM vehicles v;

CREATE VIEW v_vehicle_summary AS
SELECT v.id            AS vehicle_id,
       CAST((SELECT count(*) FROM visits s
              WHERE s.vehicle_id = v.id AND s.deleted_at IS NULL) AS INTEGER) AS visits,
       CAST(coalesce((SELECT sum(t.total) FROM v_visit_totals t
                       WHERE t.vehicle_id = v.id AND t.deleted_at IS NULL), 0) AS INTEGER) AS spent,
       CAST(coalesce((SELECT sum(t.labor) FROM v_visit_totals t
                       WHERE t.vehicle_id = v.id AND t.deleted_at IS NULL), 0) AS INTEGER) AS labor,
       CAST(coalesce((SELECT sum(t.parts) FROM v_visit_totals t
                       WHERE t.vehicle_id = v.id AND t.deleted_at IS NULL), 0) AS INTEGER) AS parts,
       CAST(coalesce((SELECT sum(t.other) FROM v_visit_totals t
                       WHERE t.vehicle_id = v.id AND t.deleted_at IS NULL), 0) AS INTEGER) AS other,
       (SELECT max(s.visited_on) FROM visits s
         WHERE s.vehicle_id = v.id AND s.deleted_at IS NULL) AS last_visit_on,
       (SELECT min(s.visited_on) FROM visits s
         WHERE s.vehicle_id = v.id AND s.deleted_at IS NULL) AS first_visit_on,
       CAST(coalesce((SELECT min(s.odometer_km) FROM visits s
                       WHERE s.vehicle_id = v.id AND s.odometer_km IS NOT NULL
                         AND s.deleted_at IS NULL), 0) AS INTEGER) AS first_km,
       (SELECT o.km FROM v_vehicle_odometer o WHERE o.vehicle_id = v.id) AS odometer_km
FROM vehicles v;

-- Регламент: когда что должно быть сделано по км и по календарю.
CREATE VIEW v_due AS
SELECT r.id              AS rule_id,
       r.vehicle_id      AS vehicle_id,
       r.title           AS title,
       r.interval_km     AS interval_km,
       r.interval_months AS interval_months,
       r.last_done_on    AS last_done_on,
       r.last_km         AS last_km,
       r.last_visit_id   AS last_visit_id,
       r.active          AS active,
       CASE WHEN r.interval_km IS NOT NULL AND r.last_km IS NOT NULL
            THEN CAST(r.last_km + r.interval_km AS INTEGER) END AS due_km,
       CASE WHEN r.interval_months IS NOT NULL AND r.last_done_on IS NOT NULL
            THEN date(r.last_done_on, '+' || r.interval_months || ' months') END AS due_on
FROM maintenance_rules r;

-- Ресурс детали: сколько км прошло до следующей установки такой же позиции.
CREATE VIEW v_part_life AS
SELECT p.id           AS part_id_installed,
       p.visit_id     AS visit_id,
       v.vehicle_id   AS vehicle_id,
       v.visited_on   AS visited_on,
       v.odometer_km  AS odometer_km,
       p.name         AS name,
       p.brand        AS brand,
       p.part_number  AS part_number,
       p.qty          AS qty,
       p.unit_price   AS unit_price,
       CAST(lead(v.odometer_km) OVER w - v.odometer_km AS INTEGER) AS run_km,
       lead(v.visited_on) OVER w AS next_on
FROM parts p
JOIN visits v ON v.id = p.visit_id
WHERE v.deleted_at IS NULL
WINDOW w AS (PARTITION BY lower(p.name), lower(coalesce(p.brand,'')), lower(coalesce(p.part_number,''))
             ORDER BY v.visited_on, p.id);
