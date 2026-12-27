SET @ddl = IF(
  (SELECT COUNT(*) FROM information_schema.COLUMNS
   WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'inpatient_price_rules'
     AND COLUMN_NAME = 'approved_by') = 0,
  'ALTER TABLE inpatient_price_rules ADD COLUMN approved_by VARCHAR(64) NOT NULL DEFAULT '''' AFTER created_by',
  'DO 0'
);
PREPARE billing_stmt FROM @ddl;
EXECUTE billing_stmt;
DEALLOCATE PREPARE billing_stmt;
