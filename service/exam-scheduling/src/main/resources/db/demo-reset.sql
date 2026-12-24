-- Explicitly destructive reset of the fixed demo dataset ONLY. Run demo-exams.sql afterwards.
START TRANSACTION;
DELETE i FROM ai_triage_exam_plan_items i JOIN ai_triage_exam_plans p ON p.plan_id=i.plan_id AND p.revision=i.revision WHERE p.patient_id='demo-patient';
DELETE FROM ai_triage_exam_plans WHERE patient_id='demo-patient';
DELETE FROM ai_triage_exam_queue_entries WHERE task_id IN ('DEMO_BLOOD','DEMO_CT','DEMO_US','QUEUE_BLOOD_SERVICE','QUEUE_BLOOD_1','QUEUE_BLOOD_2','QUEUE_CT_SERVICE','QUEUE_CT_1','QUEUE_CT_2','QUEUE_CT_3','QUEUE_CT_4','QUEUE_US_SERVICE','QUEUE_US_1','QUEUE_US_2','QUEUE_US_3');
DELETE FROM ai_triage_exam_tasks WHERE task_id IN ('DEMO_BLOOD','DEMO_CT','DEMO_US') AND patient_id='demo-patient';
DELETE FROM ai_triage_exam_tasks WHERE task_id IN ('QUEUE_CT_1','QUEUE_CT_2','QUEUE_US_1') AND patient_id IN ('queue-demo-1','queue-demo-2','queue-demo-3');
DELETE FROM ai_triage_exam_tasks WHERE source_system='demo' AND task_id IN ('QUEUE_BLOOD_SERVICE','QUEUE_BLOOD_1','QUEUE_BLOOD_2','QUEUE_CT_SERVICE','QUEUE_CT_3','QUEUE_CT_4','QUEUE_US_SERVICE','QUEUE_US_2','QUEUE_US_3') AND patient_id LIKE 'queue-demo-%';
COMMIT;
