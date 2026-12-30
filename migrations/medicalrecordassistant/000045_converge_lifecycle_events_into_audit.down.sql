CREATE TABLE IF NOT EXISTS inpatient_lifecycle_events (
    event_id VARCHAR(64) PRIMARY KEY,
    aggregate_type VARCHAR(64) NOT NULL,
    aggregate_id VARCHAR(64) NOT NULL,
    event_type VARCHAR(64) NOT NULL,
    payload_json JSON NOT NULL,
    effective_at_ms BIGINT NOT NULL,
    recorded_at_ms BIGINT NOT NULL,
    actor_id VARCHAR(64) NOT NULL,
    request_id VARCHAR(128) NOT NULL,
    idempotency_key CHAR(64) NOT NULL,
    UNIQUE KEY uk_lifecycle_idempotency (idempotency_key),
    INDEX idx_lifecycle_aggregate (aggregate_type, aggregate_id, recorded_at_ms DESC)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

INSERT IGNORE INTO inpatient_lifecycle_events
 (event_id,aggregate_type,aggregate_id,event_type,payload_json,effective_at_ms,
  recorded_at_ms,actor_id,request_id,idempotency_key)
SELECT audit_id,resource_type,resource_id,action,
       JSON_EXTRACT(details_json,'$._lifecycle.payload'),
       JSON_EXTRACT(details_json,'$._lifecycle.effective_at_ms'),
       created_at_ms,actor_id,request_id,
       SHA2(CONCAT(request_id,':',resource_type,':',action,':',resource_id),256)
FROM audit_events
WHERE JSON_EXTRACT(details_json,'$._lifecycle') IS NOT NULL;
