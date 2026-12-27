SET @add_authorization_station_scope = (
  SELECT IF(
    COUNT(*) = 0,
    'ALTER TABLE continuous_authorizations ADD COLUMN allowed_nurse_station_ids_json JSON NULL AFTER nurse_station_id',
    'SELECT 1'
  )
  FROM information_schema.COLUMNS
  WHERE TABLE_SCHEMA=DATABASE()
    AND TABLE_NAME='continuous_authorizations'
    AND COLUMN_NAME='allowed_nurse_station_ids_json'
);
PREPARE add_authorization_station_scope FROM @add_authorization_station_scope;
EXECUTE add_authorization_station_scope;
DEALLOCATE PREPARE add_authorization_station_scope;

UPDATE continuous_authorizations
SET allowed_nurse_station_ids_json=JSON_ARRAY(nurse_station_id)
WHERE allowed_nurse_station_ids_json IS NULL;

ALTER TABLE continuous_authorizations
  MODIFY COLUMN allowed_nurse_station_ids_json JSON NOT NULL;
