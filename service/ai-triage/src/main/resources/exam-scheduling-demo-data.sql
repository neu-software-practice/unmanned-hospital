-- Synthetic data for the demo profile, owned by the ai-triage service.
SET @exam_demo_now = UNIX_TIMESTAMP() * 1000;

INSERT INTO ai_triage_exam_room_configs
    (location_id, operating_status, active_service_count, updated_at_ms)
VALUES ('ct', 'OPEN', 1, @exam_demo_now)
ON DUPLICATE KEY UPDATE location_id = ai_triage_exam_room_configs.location_id;

INSERT INTO ai_triage_exam_item_locations
    (source_system, exam_item_id, location_id, estimated_service_s)
VALUES ('triage-demo', 'CT_DEMO', 'ct', 300)
ON DUPLICATE KEY UPDATE enabled = ai_triage_exam_item_locations.enabled;

INSERT INTO ai_triage_exam_tasks
    (task_id, patient_id, source_system, source_patient_id, source_order_item_id, exam_item_id,
     status, ordered_at_ms, synced_at_ms)
VALUES ('EXAM_DEMO_CT', 'P10001', 'triage-demo', 'P10001', 'ORDER_ITEM_DEMO_CT', 'CT_DEMO',
        'PENDING', @exam_demo_now, @exam_demo_now)
ON DUPLICATE KEY UPDATE status = ai_triage_exam_tasks.status;
