SET @copy_lifecycle_events = (
    SELECT IF(
        COUNT(*) > 0,
        'INSERT IGNORE INTO audit_events (audit_id,actor_id,action,resource_type,resource_id,request_id,details_json,created_at_ms) SELECT event_id,actor_id,event_type,aggregate_type,aggregate_id,request_id,JSON_OBJECT(''_lifecycle'',JSON_OBJECT(''effective_at_ms'',effective_at_ms,''payload'',payload_json)),recorded_at_ms FROM inpatient_lifecycle_events',
        'SELECT 1'
    )
    FROM information_schema.TABLES
    WHERE TABLE_SCHEMA=DATABASE()
      AND TABLE_NAME='inpatient_lifecycle_events'
);
PREPARE copy_lifecycle_events FROM @copy_lifecycle_events;
EXECUTE copy_lifecycle_events;
DEALLOCATE PREPARE copy_lifecycle_events;

DROP TABLE IF EXISTS inpatient_lifecycle_events;
