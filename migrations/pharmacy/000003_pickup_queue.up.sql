-- Enrich pharmacy dispense_orders so pharmacy owns pickup queue & dispenser redemption natively.
-- Guarded so `make migrate` can be rerun idempotently.

SET @ddl = IF(
  (SELECT COUNT(*) FROM information_schema.COLUMNS
   WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'dispense_orders' AND COLUMN_NAME = 'source') = 0,
  'ALTER TABLE dispense_orders ADD COLUMN source VARCHAR(16) NOT NULL DEFAULT ''ONLINE'' AFTER status',
  'DO 0'
);
PREPARE pharmacy_stmt FROM @ddl;
EXECUTE pharmacy_stmt;
DEALLOCATE PREPARE pharmacy_stmt;

SET @ddl = IF(
  (SELECT COUNT(*) FROM information_schema.COLUMNS
   WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'dispense_orders' AND COLUMN_NAME = 'paid_at_ms') = 0,
  'ALTER TABLE dispense_orders ADD COLUMN paid_at_ms BIGINT NOT NULL DEFAULT 0 AFTER source',
  'DO 0'
);
PREPARE pharmacy_stmt FROM @ddl;
EXECUTE pharmacy_stmt;
DEALLOCATE PREPARE pharmacy_stmt;

SET @ddl = IF(
  (SELECT COUNT(*) FROM information_schema.COLUMNS
   WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'dispense_orders' AND COLUMN_NAME = 'item_details_json') = 0,
  'ALTER TABLE dispense_orders ADD COLUMN item_details_json JSON NULL AFTER items_json',
  'DO 0'
);
PREPARE pharmacy_stmt FROM @ddl;
EXECUTE pharmacy_stmt;
DEALLOCATE PREPARE pharmacy_stmt;

SET @ddl = IF(
  (SELECT COUNT(*) FROM information_schema.STATISTICS
   WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'dispense_orders'
     AND INDEX_NAME = 'idx_dispense_pickup_queue') = 0,
  'ALTER TABLE dispense_orders ADD INDEX idx_dispense_pickup_queue (status, paid_at_ms, order_no)',
  'DO 0'
);
PREPARE pharmacy_stmt FROM @ddl;
EXECUTE pharmacy_stmt;
DEALLOCATE PREPARE pharmacy_stmt;
