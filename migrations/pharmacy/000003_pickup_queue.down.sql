SET @ddl = IF(
  (SELECT COUNT(*) FROM information_schema.STATISTICS
   WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'dispense_orders'
     AND INDEX_NAME = 'idx_dispense_pickup_queue') > 0,
  'ALTER TABLE dispense_orders DROP INDEX idx_dispense_pickup_queue',
  'DO 0'
);
PREPARE pharmacy_stmt FROM @ddl;
EXECUTE pharmacy_stmt;
DEALLOCATE PREPARE pharmacy_stmt;

SET @ddl = IF(
  (SELECT COUNT(*) FROM information_schema.COLUMNS
   WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'dispense_orders' AND COLUMN_NAME = 'item_details_json') > 0,
  'ALTER TABLE dispense_orders DROP COLUMN item_details_json',
  'DO 0'
);
PREPARE pharmacy_stmt FROM @ddl;
EXECUTE pharmacy_stmt;
DEALLOCATE PREPARE pharmacy_stmt;

SET @ddl = IF(
  (SELECT COUNT(*) FROM information_schema.COLUMNS
   WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'dispense_orders' AND COLUMN_NAME = 'paid_at_ms') > 0,
  'ALTER TABLE dispense_orders DROP COLUMN paid_at_ms',
  'DO 0'
);
PREPARE pharmacy_stmt FROM @ddl;
EXECUTE pharmacy_stmt;
DEALLOCATE PREPARE pharmacy_stmt;

SET @ddl = IF(
  (SELECT COUNT(*) FROM information_schema.COLUMNS
   WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'dispense_orders' AND COLUMN_NAME = 'source') > 0,
  'ALTER TABLE dispense_orders DROP COLUMN source',
  'DO 0'
);
PREPARE pharmacy_stmt FROM @ddl;
EXECUTE pharmacy_stmt;
DEALLOCATE PREPARE pharmacy_stmt;
