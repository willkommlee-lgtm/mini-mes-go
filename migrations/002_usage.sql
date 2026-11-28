-- Materials used per lot (counted by the worker from Kafka events)
CREATE TABLE material_usage (
    lot_id         BIGINT NOT NULL REFERENCES lots(id),
    material_code  TEXT   NOT NULL,
    scan_count     INT    NOT NULL DEFAULT 0,
    PRIMARY KEY (lot_id, material_code)
);

-- Scan events the worker has already processed (to ignore duplicates)
CREATE TABLE processed_scans (
    scan_id       BIGINT PRIMARY KEY,
    processed_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);