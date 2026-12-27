SET @ddl = IF(
  (SELECT COUNT(*) FROM information_schema.COLUMNS
   WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'inpatient_price_rules'
     AND COLUMN_NAME = 'included_item_codes_json') = 0,
  'ALTER TABLE inpatient_price_rules ADD COLUMN included_item_codes_json JSON NULL AFTER approved_by',
  'DO 0'
);
PREPARE billing_stmt FROM @ddl;
EXECUTE billing_stmt;
DEALLOCATE PREPARE billing_stmt;

UPDATE inpatient_price_rules
SET included_item_codes_json = JSON_ARRAY()
WHERE included_item_codes_json IS NULL;

ALTER TABLE inpatient_price_rules
  MODIFY COLUMN included_item_codes_json JSON NOT NULL;
