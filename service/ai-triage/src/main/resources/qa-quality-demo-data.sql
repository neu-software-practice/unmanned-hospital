-- Fictional samples for the QA dashboard, loaded only by the demo profile.
-- Scope IDs to each Shanghai week so reruns preserve the existing rows.
SET @qa_demo_today = DATE(UTC_TIMESTAMP() + INTERVAL 8 HOUR);
SET @qa_demo_current_week = DATE_SUB(@qa_demo_today, INTERVAL WEEKDAY(@qa_demo_today) DAY);
SET @qa_demo_previous_week = DATE_SUB(@qa_demo_current_week, INTERVAL 7 DAY);
SET @qa_demo_now_ms = UNIX_TIMESTAMP() * 1000;

INSERT INTO ai_triage_knowledge_queries
    (query_id, query_text, category, result_count, matched, created_at_ms, demo)
SELECT query_id, query_text, category, result_count, result_count > 0, created_at_ms, TRUE
FROM (
    SELECT CONCAT('KQ_QA_DEMO_', DATE_FORMAT(week_start, '%Y%m%d'), '_', question_no, '_', occurrence_no) AS query_id,
           query_text, category, result_count,
           (DATEDIFF(week_start, '1970-01-01') + MOD(question_no + occurrence_no * 2, 7)) * 86400000
               + (2 + occurrence_no) * 3600000 AS created_at_ms
    FROM (
        SELECT 1 AS question_no, '初诊要带什么材料？' AS query_text, 'FIRST_VISIT' AS category, 1 AS result_count, 9 AS repeat_count
        UNION ALL SELECT 2, '检查报告去哪里领取？', 'REPORT_PICKUP', 1, 7
        UNION ALL SELECT 3, '门诊楼怎么走？', 'LOCATION', 1, 6
        UNION ALL SELECT 4, '预约 CT 前要确认哪些注意事项？', 'EXAM_PREPARATION', 1, 5
        UNION ALL SELECT 5, '门诊服务几点开门、几点关门？', 'SERVICE_HOURS', 1, 4
        UNION ALL SELECT 6, '临时换院区后，原来的预约还能用吗？', NULL, 0, 4
        UNION ALL SELECT 7, '需要补打上个月的纸质门诊费用清单，去哪个窗口？', NULL, 0, 3
        UNION ALL SELECT 8, '外院电子影像上传失败，可以拷贝到哪里？', NULL, 0, 3
        UNION ALL SELECT 9, '轮椅借用点周末开放吗？', NULL, 0, 2
        UNION ALL SELECT 10, '带老人就诊，在哪里可以申请陪诊协助？', NULL, 0, 2
    ) AS questions
    CROSS JOIN (
        SELECT 0 AS occurrence_no UNION ALL SELECT 1 UNION ALL SELECT 2 UNION ALL SELECT 3 UNION ALL SELECT 4
        UNION ALL SELECT 5 UNION ALL SELECT 6 UNION ALL SELECT 7 UNION ALL SELECT 8
    ) AS occurrences
    CROSS JOIN (
        SELECT DATE(@qa_demo_current_week) AS week_start UNION ALL SELECT DATE(@qa_demo_previous_week)
    ) AS weeks
    WHERE occurrence_no < repeat_count
) AS samples
WHERE created_at_ms <= @qa_demo_now_ms
ON DUPLICATE KEY UPDATE query_id = ai_triage_knowledge_queries.query_id;

INSERT INTO ai_triage_patient_assistance_requests
    (patient_id, request_id, question, status, created_at_ms, updated_at_ms, demo)
SELECT 'qa-quality-patient', request_id, question, 'SUBMITTED', created_at_ms, created_at_ms, TRUE
FROM (
    SELECT CONCAT('HELP_QA_DEMO_', DATE_FORMAT(week_start, '%Y%m%d'), '_', request_no) AS request_id,
           question, (DATEDIFF(week_start, '1970-01-01') + day_offset) * 86400000
               + (hour_at_hospital - 8) * 3600000 AS created_at_ms
    FROM (
        SELECT 1 AS request_no, 0 AS day_offset, 10 AS hour_at_hospital, '想确认本次预约可以怎样改期。' AS question
        UNION ALL SELECT 2, 0, 14, '网页上的就诊人信息与预约凭证不一致，如何核对？'
        UNION ALL SELECT 3, 1, 9, '想确认无障碍通道从哪个入口进入。'
        UNION ALL SELECT 4, 1, 13, '帮家属取纸质报告需要提供哪些材料？'
        UNION ALL SELECT 5, 1, 16, '已上传外院报告，页面还没显示，能否帮忙确认？'
        UNION ALL SELECT 6, 2, 11, '预约已确认，但检查项目列表和短信不一致。'
        UNION ALL SELECT 7, 3, 9, '今天来院报到，预约凭证打不开。'
        UNION ALL SELECT 8, 3, 11, '想确认线下补打费用清单的窗口。'
        UNION ALL SELECT 9, 3, 14, '小程序显示已经缴费，但没有生成凭证。'
        UNION ALL SELECT 10, 3, 16, '取消预约后想了解何时可以重新预约。'
        UNION ALL SELECT 11, 4, 10, '想确认周末轮椅借用点是否开放。'
        UNION ALL SELECT 12, 4, 14, '家里老人两项检查时间重叠，想问如何调整。'
        UNION ALL SELECT 13, 4, 16, '跨院区复诊，想确认应该去哪个院区报到。'
        UNION ALL SELECT 14, 5, 11, '预约凭证上没有检查室地址，能帮忙确认吗？'
    ) AS assistance
    CROSS JOIN (
        SELECT DATE(@qa_demo_current_week) AS week_start UNION ALL SELECT DATE(@qa_demo_previous_week)
    ) AS weeks
) AS samples
WHERE created_at_ms <= @qa_demo_now_ms
ON DUPLICATE KEY UPDATE request_id = ai_triage_patient_assistance_requests.request_id;


-- Historical visits are linked only to a synthetic patient and unpublished slots.
-- UTC midnight corresponds to 08:00 in Shanghai.
CREATE TEMPORARY TABLE qa_demo_visit_rows AS
SELECT
    CONCAT(DATE_FORMAT(weeks.week_start, '%Y%m%d'), '_', departments.code, '_', cases.case_number) AS sample_key,
    departments.department,
    DATE_ADD(weeks.week_start, INTERVAL MOD(cases.case_number + departments.day_offset, 7) DAY) AS visit_date,
    cases.case_number <= departments.bookings AS booked,
    cases.case_number <= departments.completed AS completed,
    CASE
        WHEN cases.case_number <= departments.suitable THEN TRUE
        WHEN cases.case_number <= departments.reviewed THEN FALSE
    END AS suitable
FROM (
    SELECT DATE(@qa_demo_current_week) AS week_start
    UNION ALL SELECT DATE(@qa_demo_previous_week)
) AS weeks
CROSS JOIN (
    SELECT 'resp' AS code, '全科/呼吸内科' AS department, 0 AS day_offset,
           8 AS recommendations, 6 AS bookings, 4 AS completed, 3 AS reviewed, 2 AS suitable
    UNION ALL SELECT 'skin', '皮肤科', 1, 7, 5, 4, 3, 3
    UNION ALL SELECT 'gi', '消化内科', 2, 7, 5, 4, 3, 2
    UNION ALL SELECT 'cardio', '心内科门诊', 3, 6, 5, 3, 2, 2
    UNION ALL SELECT 'ortho', '骨科', 4, 6, 4, 3, 2, 1
    UNION ALL SELECT 'gyn', '妇科', 5, 5, 4, 3, 2, 2
    UNION ALL SELECT 'neuro', '神经内科', 6, 5, 3, 2, 1, 1
    UNION ALL SELECT 'surgery', '普外科', 0, 4, 3, 2, 1, 1
    UNION ALL SELECT 'renal', '肾内科门诊', 1, 4, 3, 2, 2, 1
    UNION ALL SELECT 'blood', '血液科门诊', 2, 3, 2, 1, 1, 1
) AS departments
JOIN (
    SELECT 1 AS case_number
    UNION ALL SELECT 2 UNION ALL SELECT 3 UNION ALL SELECT 4
    UNION ALL SELECT 5 UNION ALL SELECT 6 UNION ALL SELECT 7 UNION ALL SELECT 8
) AS cases ON cases.case_number <= departments.recommendations
WHERE DATE_ADD(weeks.week_start, INTERVAL MOD(cases.case_number + departments.day_offset, 7) DAY) < @qa_demo_today;

INSERT INTO ai_triage_slots (slot_id, doctor_id, doctor_name, department, visit_date, time_slot, capacity, published)
SELECT CONCAT('SLOT_QA_DEMO_', sample_key), CONCAT('DOC_QA_DEMO_', sample_key), '历史样例号源',
       department, visit_date, 'AM', 1, FALSE
FROM qa_demo_visit_rows
WHERE booked
ON DUPLICATE KEY UPDATE slot_id = ai_triage_slots.slot_id;

INSERT INTO ai_triage_appointments (appointment_id, patient_id, slot_id, status, created_at_ms)
SELECT CONCAT('APPT_QA_DEMO_', sample_key), 'qa-quality-patient', CONCAT('SLOT_QA_DEMO_', sample_key),
       'BOOKED', DATEDIFF(visit_date, '1970-01-01') * 86400000 + 10 * 60000
FROM qa_demo_visit_rows
WHERE booked
ON DUPLICATE KEY UPDATE appointment_id = ai_triage_appointments.appointment_id;

INSERT INTO ai_triage_appointment_visits (appointment_id, status, checked_in_at_ms)
SELECT CONCAT('APPT_QA_DEMO_', sample_key), 'COMPLETED',
       DATEDIFF(visit_date, '1970-01-01') * 86400000 + 3600000
FROM qa_demo_visit_rows
WHERE completed
ON DUPLICATE KEY UPDATE status = ai_triage_appointment_visits.status;

INSERT INTO ai_triage_recommendations (recommendation_id, patient_id, department, created_at_ms, appointment_id)
SELECT CONCAT('REC_QA_DEMO_', sample_key), 'qa-quality-patient', department,
       DATEDIFF(visit_date, '1970-01-01') * 86400000,
       CASE WHEN booked THEN CONCAT('APPT_QA_DEMO_', sample_key) END
FROM qa_demo_visit_rows
WHERE TRUE
ON DUPLICATE KEY UPDATE recommendation_id = ai_triage_recommendations.recommendation_id;

INSERT INTO ai_triage_recommendation_feedback (recommendation_id, actor_role, suitable, reason, updated_at_ms)
SELECT CONCAT('REC_QA_DEMO_', sample_key), 'PATIENT', suitable,
       CASE WHEN suitable THEN '推荐科室与实际就诊需求一致' ELSE '接诊后转到其他科室继续就诊' END,
       DATEDIFF(visit_date, '1970-01-01') * 86400000 + 4 * 3600000
FROM qa_demo_visit_rows
WHERE suitable IS NOT NULL
ON DUPLICATE KEY UPDATE suitable = ai_triage_recommendation_feedback.suitable;

DROP TEMPORARY TABLE qa_demo_visit_rows;
