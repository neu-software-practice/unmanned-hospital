-- Repair only outpatient tasks/events proven to come from the retired CT/US
-- rewrite. This deliberately leaves item-to-room configuration untouched.
UPDATE ai_triage_exam_tasks AS task
   SET exam_item_id = CASE task.exam_item_id
           WHEN 'ct' THEN 'CT'
           WHEN 'ultrasound' THEN 'US'
       END
 WHERE task.source_system = 'outpatient'
   AND task.status = 'PENDING'
   AND (
       (task.exam_item_id = 'ct'
           AND EXISTS (
               SELECT 1
                 FROM ai_triage_exam_orders AS orders
                 JOIN ai_triage_encounters AS encounter
                   ON encounter.encounter_id = orders.encounter_id
                 JOIN ai_triage_appointments AS appointment
                   ON appointment.appointment_id = encounter.appointment_id
                WHERE orders.exam_id = task.task_id
                  AND orders.exam_id = task.source_order_item_id
                  AND orders.encounter_id = task.source_order_id
                  AND appointment.appointment_id = task.source_registration_id
                  AND appointment.patient_id = task.source_patient_id
                  AND orders.code = 'CT'))
       OR
       (task.exam_item_id = 'ultrasound'
           AND EXISTS (
               SELECT 1
                 FROM ai_triage_exam_orders AS orders
                 JOIN ai_triage_encounters AS encounter
                   ON encounter.encounter_id = orders.encounter_id
                 JOIN ai_triage_appointments AS appointment
                   ON appointment.appointment_id = encounter.appointment_id
                WHERE orders.exam_id = task.task_id
                  AND orders.exam_id = task.source_order_item_id
                  AND orders.encounter_id = task.source_order_id
                  AND appointment.appointment_id = task.source_registration_id
                  AND appointment.patient_id = task.source_patient_id
                  AND orders.code = 'US'))
   );

-- A PROCESSING row may already be in flight, and a SENT row is delivery
-- history. Only pending or failed events with no lease are safe to rewrite.
UPDATE ai_triage_lab_outbox AS event
   SET payload = REPLACE(
       REPLACE(event.payload, '"exam_item_id":"ct"', '"exam_item_id":"CT"'),
       '"exam_item_id":"ultrasound"', '"exam_item_id":"US"')
 WHERE event.event_type = 'TASK_SYNC'
   AND event.status IN ('PENDING', 'RETRY')
   AND event.lease_id IS NULL
   AND event.payload LIKE '%"source_system":"outpatient"%'
   AND LOCATE(CONCAT('"task_id":"', event.exam_id, '"'), event.payload) > 0
   AND LOCATE(CONCAT('"source_order_item_id":"', event.exam_id, '"'), event.payload) > 0
   AND (
       (event.payload LIKE '%"exam_item_id":"ct"%'
           AND EXISTS (
               SELECT 1
                 FROM ai_triage_exam_orders AS orders
                WHERE orders.exam_id = event.exam_id
                  AND orders.code = 'CT'))
       OR
       (event.payload LIKE '%"exam_item_id":"ultrasound"%'
           AND EXISTS (
               SELECT 1
                 FROM ai_triage_exam_orders AS orders
                WHERE orders.exam_id = event.exam_id
                  AND orders.code = 'US'))
   );
