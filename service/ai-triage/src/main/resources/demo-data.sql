-- Doctor identifiers and display details match cmd/seed-records.
INSERT INTO ai_triage_slots (slot_id, doctor_id, doctor_name, department, visit_date, time_slot, capacity, published)
SELECT CONCAT('SLOT_', doctor_id, '_', DATE_FORMAT(visit_date, '%Y%m%d'), '_', time_slot),
       doctor_id, doctor_name, department, visit_date, time_slot, 5, TRUE
FROM (
    SELECT 'DOC_001' AS doctor_id, '张文远' AS doctor_name, '全科/呼吸内科' AS department
    UNION ALL SELECT 'DOC_002', '李舒雅', '皮肤科'
    UNION ALL SELECT 'DOC_003', '赵明哲', '皮肤科'
    UNION ALL SELECT 'DOC_004', '王建国', '消化内科'
) doctors
CROSS JOIN (
    SELECT DATE_ADD(DATE(UTC_TIMESTAMP() + INTERVAL 8 HOUR), INTERVAL day_offset DAY) AS visit_date
    FROM (
        SELECT 0 AS day_offset UNION ALL SELECT 1 UNION ALL SELECT 2 UNION ALL
        SELECT 3 UNION ALL SELECT 4 UNION ALL SELECT 5 UNION ALL SELECT 6
    ) offsets
) dates
CROSS JOIN (SELECT 'AM' AS time_slot UNION ALL SELECT 'PM') periods
WHERE TRUE
ON DUPLICATE KEY UPDATE published = ai_triage_slots.published;
