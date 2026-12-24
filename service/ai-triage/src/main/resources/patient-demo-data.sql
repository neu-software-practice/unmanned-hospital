-- Seed a few past and upcoming appointments for the two local demonstration accounts.
SET @patient_demo_today = DATE(UTC_TIMESTAMP() + INTERVAL 8 HOUR);
SET @patient_demo_now = UNIX_TIMESTAMP() * 1000;

INSERT INTO ai_triage_slots (slot_id, doctor_id, doctor_name, department, visit_date, time_slot, capacity, published)
SELECT CONCAT('SLOT_', doctor_id, '_', DATE_FORMAT(visit_date, '%Y%m%d'), '_', time_slot),
       doctor_id, doctor_name, department, visit_date, time_slot, 5, TRUE
FROM (
    SELECT 'DOC_001' AS doctor_id, '张文远' AS doctor_name, '全科/呼吸内科' AS department
    UNION ALL SELECT 'DOC_002', '李舒雅', '皮肤科'
    UNION ALL SELECT 'DOC_003', '赵明哲', '皮肤科'
    UNION ALL SELECT 'DOC_004', '王建国', '消化内科'
) AS doctors
CROSS JOIN (
    SELECT DATE_ADD(@patient_demo_today, INTERVAL -15 DAY) AS visit_date
    UNION ALL SELECT DATE_ADD(@patient_demo_today, INTERVAL -12 DAY)
    UNION ALL SELECT DATE_ADD(@patient_demo_today, INTERVAL -8 DAY)
    UNION ALL SELECT DATE_ADD(@patient_demo_today, INTERVAL -5 DAY)
    UNION ALL SELECT DATE_ADD(@patient_demo_today, INTERVAL 2 DAY)
    UNION ALL SELECT DATE_ADD(@patient_demo_today, INTERVAL 3 DAY)
    UNION ALL SELECT DATE_ADD(@patient_demo_today, INTERVAL 4 DAY)
) AS dates
CROSS JOIN (SELECT 'AM' AS time_slot UNION ALL SELECT 'PM') AS periods
WHERE 1 = 1
ON DUPLICATE KEY UPDATE doctor_name = VALUES(doctor_name), department = VALUES(department);

INSERT INTO ai_triage_appointments (appointment_id, patient_id, slot_id, status, created_at_ms)
SELECT sample.appointment_id, sample.patient_id, slots.slot_id, sample.status, @patient_demo_now + sample.created_day_offset * 86400000
FROM (
    SELECT 'APPT_DEMO_ZHANG_001' AS appointment_id, 'P10001' AS patient_id, 'DOC_001' AS doctor_id, -15 AS visit_day_offset, 'AM' AS time_slot, 'BOOKED' AS status, -15 AS created_day_offset
    UNION ALL SELECT 'APPT_DEMO_ZHANG_002', 'P10001', 'DOC_002', 3, 'PM', 'CANCELLED', -2
    UNION ALL SELECT 'APPT_DEMO_ZHANG_003', 'P10001', 'DOC_001', 2, 'AM', 'BOOKED', -1
    UNION ALL SELECT 'APPT_DEMO_LI_001', 'P10002', 'DOC_004', -12, 'AM', 'BOOKED', -12
    UNION ALL SELECT 'APPT_DEMO_LI_002', 'P10002', 'DOC_003', 4, 'PM', 'BOOKED', -1
    UNION ALL SELECT 'APPT_DEMO_LI_003', 'P10002', 'DOC_004', -8, 'PM', 'CANCELLED', -9
) AS sample
JOIN ai_triage_slots slots
  ON slots.doctor_id = sample.doctor_id
 AND slots.visit_date = DATE_ADD(@patient_demo_today, INTERVAL sample.visit_day_offset DAY)
 AND slots.time_slot = sample.time_slot
WHERE 1 = 1
ON DUPLICATE KEY UPDATE slot_id = VALUES(slot_id), status = VALUES(status), created_at_ms = VALUES(created_at_ms);

INSERT INTO ai_triage_appointment_visits (appointment_id, status, checked_in_at_ms) VALUES
    ('APPT_DEMO_ZHANG_001', 'COMPLETED', @patient_demo_now - 15 * 86400000),
    ('APPT_DEMO_LI_001', 'COMPLETED', @patient_demo_now - 12 * 86400000),
    ('APPT_DEMO_LI_003', NULL, NULL)
ON DUPLICATE KEY UPDATE status = VALUES(status), checked_in_at_ms = VALUES(checked_in_at_ms);

INSERT INTO ai_triage_booking_requests (patient_id, request_id, slot_id, appointment_id)
SELECT patient_id, CONCAT('demo-seed:', appointment_id), slot_id, appointment_id
FROM ai_triage_appointments
WHERE appointment_id IN (
    'APPT_DEMO_ZHANG_001', 'APPT_DEMO_ZHANG_002', 'APPT_DEMO_ZHANG_003',
    'APPT_DEMO_LI_001', 'APPT_DEMO_LI_002', 'APPT_DEMO_LI_003'
)
ON DUPLICATE KEY UPDATE request_id = request_id;
