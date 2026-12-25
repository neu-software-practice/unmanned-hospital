-- SQLite equivalent of migrations/pharmacy/000003_pickup_queue.up.sql.
ALTER TABLE dispense_orders ADD COLUMN item_details_json JSON NULL;
ALTER TABLE dispense_orders ADD COLUMN source VARCHAR(16) NOT NULL DEFAULT 'ONLINE';
ALTER TABLE dispense_orders ADD COLUMN paid_at_ms BIGINT NOT NULL DEFAULT 0;
CREATE INDEX IF NOT EXISTS idx_dispense_pickup_queue ON dispense_orders(status, paid_at_ms, order_no);
