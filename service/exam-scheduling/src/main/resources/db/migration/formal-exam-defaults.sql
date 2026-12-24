-- Shared hospital_triage defaults for outpatient examination scheduling.
-- Additive and idempotent: existing rooms and item mappings always win.
INSERT INTO ai_triage_exam_room_configs(location_id,operating_status,active_service_count,updated_at_ms)
SELECT defaults.location_id,'OPEN',1,UNIX_TIMESTAMP()*1000
FROM (
    SELECT 'blood' AS location_id
    UNION ALL SELECT 'ct'
    UNION ALL SELECT 'ultrasound'
) AS defaults
JOIN ai_triage_navigation_locations AS location
  ON location.location_id=defaults.location_id
LEFT JOIN ai_triage_exam_room_configs AS configured
  ON configured.location_id=defaults.location_id
WHERE configured.location_id IS NULL;

INSERT INTO ai_triage_exam_item_locations(source_system,exam_item_id,location_id,estimated_service_s)
SELECT 'outpatient',defaults.exam_item_id,defaults.location_id,defaults.estimated_service_s
FROM (
    SELECT 'CBC' AS exam_item_id,'blood' AS location_id,120 AS estimated_service_s
    UNION ALL SELECT 'URINE','blood',120
    UNION ALL SELECT 'GLU','blood',120
    UNION ALL SELECT 'CRP','blood',120
    UNION ALL SELECT 'LIVER','blood',120
    UNION ALL SELECT 'RENAL','blood',120
    UNION ALL SELECT 'CT','ct',600
    UNION ALL SELECT 'US','ultrasound',480
) AS defaults
JOIN ai_triage_exam_room_configs AS room
  ON room.location_id=defaults.location_id
LEFT JOIN ai_triage_exam_item_locations AS configured
  ON configured.source_system='outpatient'
 AND configured.exam_item_id=defaults.exam_item_id
WHERE configured.source_system IS NULL;
