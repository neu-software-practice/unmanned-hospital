-- Fictional outpatient history for the schedule demand forecast.
--
-- The dates cover every demo schedule week in schedule-demo-data.sql and the
-- next two-week forecast window. Dedicated HIST identifiers keep these rows
-- away from patient-facing demo accounts. Re-running this script is idempotent.

DROP TEMPORARY TABLE IF EXISTS ai_triage_demo_history_weeks;
CREATE TEMPORARY TABLE ai_triage_demo_history_weeks (
    week_start DATE PRIMARY KEY
);

INSERT INTO ai_triage_demo_history_weeks (week_start) VALUES
    ('2026-10-05'), ('2026-10-12'), ('2026-10-19'), ('2026-10-26'),
    ('2026-11-02'), ('2026-11-09'), ('2026-11-16'), ('2026-11-23'),
    ('2026-11-30'), ('2026-12-07'), ('2026-12-14'), ('2026-12-21'),
    ('2026-12-28'), ('2027-01-04'), ('2027-01-11'), ('2027-01-18'),
    ('2027-01-25'), ('2027-02-01'), ('2027-02-08'), ('2027-02-15');

DROP TEMPORARY TABLE IF EXISTS ai_triage_demo_history_profiles;
CREATE TEMPORARY TABLE ai_triage_demo_history_profiles (
    profile_code VARCHAR(16) CHARACTER SET ascii COLLATE ascii_bin PRIMARY KEY,
    doctor_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    doctor_name VARCHAR(100) NOT NULL,
    department VARCHAR(100) NOT NULL,
    weekday_offset INT NOT NULL,
    time_slot VARCHAR(2) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    capacity INT NOT NULL,
    booked INT NOT NULL,
    cancelled INT NOT NULL,
    attended INT NOT NULL
);

-- SKIN and GI deliberately exceed 85% utilization and should recommend adding
-- one doctor. NEURO and ORTHO use two doctors below 45% and should recommend
-- reducing to one. BLOOD and GENERAL stay near the balanced range.
INSERT INTO ai_triage_demo_history_profiles
    (profile_code, doctor_id, doctor_name, department, weekday_offset, time_slot,
     capacity, booked, cancelled, attended) VALUES
    ('SKIN',    'DOC_DEMO_006', '陈雨桐', '皮肤科',       0, 'AM', 10,  9, 1, 8),
    ('GI',      'DOC_DEMO_010', '梁志远', '消化内科',     1, 'PM', 12, 11, 1, 9),
    ('NEURO_A', 'DOC_DEMO_033', '徐景行', '神经内科',     0, 'PM', 10,  2, 1, 2),
    ('NEURO_B', 'DOC_DEMO_034', '马晓彤', '神经内科',     0, 'PM', 10,  2, 1, 1),
    ('ORTHO_A', 'DOC_DEMO_045', '沈浩然', '骨科',         3, 'AM', 12,  2, 1, 2),
    ('ORTHO_B', 'DOC_DEMO_046', '刘诗涵', '骨科',         3, 'AM', 12,  2, 0, 1),
    ('BLOOD',   'DOC_DEMO_027', '李彦霖', '血液科门诊',   4, 'AM', 10,  6, 1, 5),
    ('GENERAL', 'DOC_DEMO_001', '陈明远', '全科/呼吸内科', 2, 'PM', 10,  6, 1, 5);

INSERT INTO ai_triage_slots
    (slot_id, doctor_id, doctor_name, department, visit_date, time_slot, capacity, published)
SELECT CONCAT('SLOT_HIST_', profile.profile_code, '_',
              DATE_FORMAT(DATE_ADD(history_week.week_start,
                                   INTERVAL profile.weekday_offset DAY), '%Y%m%d')),
       profile.doctor_id, profile.doctor_name, profile.department,
       DATE_ADD(history_week.week_start, INTERVAL profile.weekday_offset DAY),
       profile.time_slot, profile.capacity, TRUE
  FROM ai_triage_demo_history_weeks history_week
 CROSS JOIN ai_triage_demo_history_profiles profile
 WHERE 1 = 1
ON DUPLICATE KEY UPDATE
    doctor_name = VALUES(doctor_name), department = VALUES(department),
    capacity = VALUES(capacity), published = TRUE;

DROP TEMPORARY TABLE IF EXISTS ai_triage_demo_history_numbers;
CREATE TEMPORARY TABLE ai_triage_demo_history_numbers (
    number_value INT PRIMARY KEY
);

INSERT INTO ai_triage_demo_history_numbers (number_value) VALUES
    (1), (2), (3), (4), (5), (6), (7), (8), (9), (10), (11), (12);

INSERT INTO ai_triage_appointments
    (appointment_id, patient_id, slot_id, status, created_at_ms)
SELECT CONCAT('APPT_HIST_', profile.profile_code, '_',
              DATE_FORMAT(DATE_ADD(history_week.week_start,
                                   INTERVAL profile.weekday_offset DAY), '%Y%m%d'), '_',
              LPAD(sequence.number_value, 2, '0')),
       CONCAT('P_HIST_', profile.profile_code, '_',
              DATE_FORMAT(history_week.week_start, '%Y%m%d'), '_',
              LPAD(sequence.number_value, 2, '0')),
       slot.slot_id,
       CASE WHEN sequence.number_value <= profile.booked THEN 'BOOKED' ELSE 'CANCELLED' END,
       CAST(UNIX_TIMESTAMP(CONCAT(
           DATE_FORMAT(DATE_SUB(DATE_ADD(history_week.week_start,
                                         INTERVAL profile.weekday_offset DAY), INTERVAL 7 DAY), '%Y-%m-%d'),
           ' 09:00:00')) * 1000 + sequence.number_value AS SIGNED)
  FROM ai_triage_demo_history_weeks history_week
 CROSS JOIN ai_triage_demo_history_profiles profile
  JOIN ai_triage_demo_history_numbers sequence
    ON sequence.number_value <= profile.booked + profile.cancelled
  JOIN ai_triage_slots slot
    ON slot.doctor_id = profile.doctor_id
   AND slot.visit_date = DATE_ADD(history_week.week_start, INTERVAL profile.weekday_offset DAY)
   AND slot.time_slot = profile.time_slot
 WHERE 1 = 1
ON DUPLICATE KEY UPDATE
    patient_id = VALUES(patient_id), slot_id = VALUES(slot_id),
    status = VALUES(status), created_at_ms = VALUES(created_at_ms);

INSERT INTO ai_triage_appointment_visits (appointment_id, status, checked_in_at_ms)
SELECT CONCAT('APPT_HIST_', profile.profile_code, '_',
              DATE_FORMAT(DATE_ADD(history_week.week_start,
                                   INTERVAL profile.weekday_offset DAY), '%Y%m%d'), '_',
              LPAD(sequence.number_value, 2, '0')),
       'COMPLETED',
       CAST(UNIX_TIMESTAMP(CONCAT(
           DATE_FORMAT(DATE_ADD(history_week.week_start,
                                INTERVAL profile.weekday_offset DAY), '%Y-%m-%d'),
           CASE profile.time_slot WHEN 'AM' THEN ' 08:00:00' ELSE ' 13:00:00' END))
           * 1000 + sequence.number_value AS SIGNED)
  FROM ai_triage_demo_history_weeks history_week
 CROSS JOIN ai_triage_demo_history_profiles profile
  JOIN ai_triage_demo_history_numbers sequence
    ON sequence.number_value <= profile.attended
 WHERE 1 = 1
ON DUPLICATE KEY UPDATE
    status = VALUES(status), checked_in_at_ms = VALUES(checked_in_at_ms);

DROP TEMPORARY TABLE ai_triage_demo_history_numbers;
DROP TEMPORARY TABLE ai_triage_demo_history_profiles;
DROP TEMPORARY TABLE ai_triage_demo_history_weeks;
