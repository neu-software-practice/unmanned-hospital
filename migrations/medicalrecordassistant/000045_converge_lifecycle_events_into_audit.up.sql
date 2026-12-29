INSERT IGNORE INTO audit_events
 (audit_id,actor_id,action,resource_type,resource_id,request_id,details_json,created_at_ms)
SELECT event_id,actor_id,event_type,aggregate_type,aggregate_id,request_id,
       JSON_OBJECT(
         '_lifecycle',JSON_OBJECT(
           'effective_at_ms',effective_at_ms,
           'payload',payload_json
         )
       ),
       recorded_at_ms
FROM inpatient_lifecycle_events;

DROP TABLE IF EXISTS inpatient_lifecycle_events;
