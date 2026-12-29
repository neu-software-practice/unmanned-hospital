-- Run after the agreed navigation schema/data and A's V1 six-table schema.
-- Bind @demo_patient to a dedicated gateway patient before importing.
SET @demo_patient = 'demo-patient';
SET @now_ms = UNIX_TIMESTAMP(CURRENT_TIMESTAMP(3))*1000;
START TRANSACTION;
INSERT INTO ai_triage_exam_room_configs(location_id,operating_status,active_service_count,updated_at_ms) VALUES
 ('blood','OPEN',1,@now_ms),('ct','OPEN',1,@now_ms),('ultrasound','OPEN',1,@now_ms)
 ON DUPLICATE KEY UPDATE location_id=VALUES(location_id);
INSERT INTO ai_triage_exam_item_locations(source_system,exam_item_id,location_id,estimated_service_s) VALUES
 ('demo','ITEM_BLOOD','blood',120),('demo','ITEM_CT','ct',600),('demo','ITEM_US','ultrasound',480)
 ON DUPLICATE KEY UPDATE source_system=VALUES(source_system);
INSERT INTO ai_triage_exam_tasks(task_id,patient_id,source_system,source_patient_id,source_order_item_id,exam_item_id,status,ordered_at_ms,synced_at_ms) VALUES
 ('DEMO_BLOOD',@demo_patient,'demo',@demo_patient,'DEMO_BLOOD','ITEM_BLOOD','PENDING',@now_ms,@now_ms),
 ('DEMO_CT',@demo_patient,'demo',@demo_patient,'DEMO_CT','ITEM_CT','PENDING',@now_ms,@now_ms),
 ('DEMO_US',@demo_patient,'demo',@demo_patient,'DEMO_US','ITEM_US','PENDING',@now_ms,@now_ms)
 ON DUPLICATE KEY UPDATE task_id=VALUES(task_id);
-- Background queue placeholders are intentionally not generated.
COMMIT;
