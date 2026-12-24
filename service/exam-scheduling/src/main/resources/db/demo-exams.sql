-- Run after the agreed navigation schema/data and A's V1 six-table schema.
-- Bind @demo_patient to a dedicated gateway patient before importing.
SET @demo_patient = 'demo-patient';
SET @now_ms = UNIX_TIMESTAMP(CURRENT_TIMESTAMP(3))*1000;
-- Put demo waiting tickets ahead of an already-arrived demo patient as well.
SET @queue_join_ms = LEAST(@now_ms-120000,COALESCE((SELECT MIN(joined_at_ms) FROM ai_triage_exam_queue_entries WHERE task_id IN ('DEMO_BLOOD','DEMO_CT','DEMO_US')),@now_ms)-120000);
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
-- Only these dedicated background fixtures are refreshed; patient tasks above keep progress.
INSERT INTO ai_triage_exam_tasks(task_id,patient_id,source_system,source_patient_id,source_order_item_id,exam_item_id,status,ordered_at_ms,synced_at_ms) VALUES
 ('QUEUE_BLOOD_SERVICE','queue-demo-blood-service','demo','queue-demo-blood-service','QUEUE_BLOOD_SERVICE','ITEM_BLOOD','PENDING',@queue_join_ms-60000,@now_ms),
 ('QUEUE_BLOOD_1','queue-demo-blood-1','demo','queue-demo-blood-1','QUEUE_BLOOD_1','ITEM_BLOOD','PENDING',@queue_join_ms-60000,@now_ms),
 ('QUEUE_BLOOD_2','queue-demo-blood-2','demo','queue-demo-blood-2','QUEUE_BLOOD_2','ITEM_BLOOD','PENDING',@queue_join_ms-60000,@now_ms),
 ('QUEUE_CT_SERVICE','queue-demo-ct-service','demo','queue-demo-ct-service','QUEUE_CT_SERVICE','ITEM_CT','PENDING',@queue_join_ms-60000,@now_ms),
 ('QUEUE_CT_1','queue-demo-1','demo','queue-demo-1','QUEUE_CT_1','ITEM_CT','PENDING',@queue_join_ms-60000,@now_ms),
 ('QUEUE_CT_2','queue-demo-2','demo','queue-demo-2','QUEUE_CT_2','ITEM_CT','PENDING',@queue_join_ms-60000,@now_ms),
 ('QUEUE_CT_3','queue-demo-ct-3','demo','queue-demo-ct-3','QUEUE_CT_3','ITEM_CT','PENDING',@queue_join_ms-60000,@now_ms),
 ('QUEUE_CT_4','queue-demo-ct-4','demo','queue-demo-ct-4','QUEUE_CT_4','ITEM_CT','PENDING',@queue_join_ms-60000,@now_ms),
 ('QUEUE_US_SERVICE','queue-demo-us-service','demo','queue-demo-us-service','QUEUE_US_SERVICE','ITEM_US','PENDING',@queue_join_ms-60000,@now_ms),
 ('QUEUE_US_1','queue-demo-3','demo','queue-demo-3','QUEUE_US_1','ITEM_US','PENDING',@queue_join_ms-60000,@now_ms),
 ('QUEUE_US_2','queue-demo-us-2','demo','queue-demo-us-2','QUEUE_US_2','ITEM_US','PENDING',@queue_join_ms-60000,@now_ms),
 ('QUEUE_US_3','queue-demo-us-3','demo','queue-demo-us-3','QUEUE_US_3','ITEM_US','PENDING',@queue_join_ms-60000,@now_ms)
 ON DUPLICATE KEY UPDATE synced_at_ms=VALUES(synced_at_ms);
INSERT INTO ai_triage_exam_queue_entries(queue_entry_id,task_id,location_id,status,priority,joined_at_ms,service_started_at_ms,service_ended_at_ms) VALUES
 ('DEMO_Q_BLOOD_SERVICE','QUEUE_BLOOD_SERVICE','blood','IN_SERVICE',0,@queue_join_ms-60000,@now_ms-30000,NULL),
 ('DEMO_Q_BLOOD_1','QUEUE_BLOOD_1','blood','WAITING',0,@queue_join_ms,NULL,NULL),
 ('DEMO_Q_BLOOD_2','QUEUE_BLOOD_2','blood','WAITING',0,@queue_join_ms+1000,NULL,NULL),
 ('DEMO_Q_CT_SERVICE','QUEUE_CT_SERVICE','ct','IN_SERVICE',0,@queue_join_ms-60000,@now_ms-30000,NULL),
 ('DEMO_Q_CT_1','QUEUE_CT_1','ct','WAITING',0,@queue_join_ms,NULL,NULL),
 ('DEMO_Q_CT_2','QUEUE_CT_2','ct','WAITING',0,@queue_join_ms+1000,NULL,NULL),
 ('DEMO_Q_CT_3','QUEUE_CT_3','ct','WAITING',0,@queue_join_ms+2000,NULL,NULL),
 ('DEMO_Q_CT_4','QUEUE_CT_4','ct','WAITING',0,@queue_join_ms+3000,NULL,NULL),
 ('DEMO_Q_US_SERVICE','QUEUE_US_SERVICE','ultrasound','IN_SERVICE',0,@queue_join_ms-60000,@now_ms-30000,NULL),
 ('DEMO_Q_US_1','QUEUE_US_1','ultrasound','WAITING',0,@queue_join_ms,NULL,NULL),
 ('DEMO_Q_US_2','QUEUE_US_2','ultrasound','WAITING',0,@queue_join_ms+1000,NULL,NULL),
 ('DEMO_Q_US_3','QUEUE_US_3','ultrasound','WAITING',0,@queue_join_ms+2000,NULL,NULL)
 ON DUPLICATE KEY UPDATE status=VALUES(status),joined_at_ms=VALUES(joined_at_ms),service_started_at_ms=VALUES(service_started_at_ms),service_ended_at_ms=VALUES(service_ended_at_ms);
COMMIT;
