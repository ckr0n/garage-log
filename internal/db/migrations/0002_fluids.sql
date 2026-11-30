-- 0002_fluids.sql — замеры и доливы жидкостей (в первую очередь масло ДВС).
-- Смысл: расход масла считается не «на глаз», а как долито/пройдено между
-- двумя заправками до одного и того же уровня.

CREATE TABLE fluid_readings (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    vehicle_id INTEGER NOT NULL REFERENCES vehicles(id) ON DELETE CASCADE,
    fluid      TEXT NOT NULL DEFAULT 'engine_oil'
               CHECK (fluid IN ('engine_oil','coolant','brake','transmission','washer','power_steering')),
    checked_on TEXT NOT NULL,
    km         INTEGER NOT NULL CHECK (km >= 0),
    action     TEXT NOT NULL DEFAULT 'check' CHECK (action IN ('check','topup','change')),
    amount_ml  INTEGER CHECK (amount_ml IS NULL OR amount_ml >= 0),
    level      TEXT CHECK (level IN ('below_min','min','mid','max')),
    note       TEXT,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);
CREATE INDEX ix_fluid_vehicle ON fluid_readings(vehicle_id, fluid, km);

-- Интервал «долив → долив»: сколько мл ушло на 1000 км.
CREATE VIEW v_fluid_intervals AS
SELECT r.vehicle_id AS vehicle_id,
       r.fluid      AS fluid,
       lag(r.checked_on) OVER w AS from_on,
       lag(r.km)         OVER w AS from_km,
       r.checked_on      AS to_on,
       r.km              AS to_km,
       CAST(r.km - lag(r.km) OVER w AS INTEGER) AS km,
       r.amount_ml       AS amount_ml,
       CAST(r.amount_ml * 1000.0 / (r.km - lag(r.km) OVER w) AS REAL) AS ml_per_1000km
FROM fluid_readings r
WHERE r.action = 'topup'
WINDOW w AS (PARTITION BY r.vehicle_id, r.fluid ORDER BY r.km, r.id);
