-- The demo profile uses the joint gateway's seeded patient_zhang account (P10001).
SET @care_demo_now = UNIX_TIMESTAMP() * 1000;
SET @care_demo_day = 86400000;

INSERT INTO ai_triage_care_documents (patient_id, kind, document_id, status, created_at_ms, demo, body) VALUES
    ('P10001', 'EXAM', 'RPT_DEMO_001', 'COMPLETED', @care_demo_now - 2 * @care_demo_day, TRUE,
     JSON_OBJECT('item_name', '血常规（演示）', 'type', '检验', 'doctor_name', '张文远',
       'completed_at_ms', @care_demo_now - 2 * @care_demo_day,
       'result', '白细胞(WBC)：6.0×10^9/L，参考范围 3.5–9.5，正常；血红蛋白(HGB)：144g/L，参考范围 130–175，正常')),
    ('P10001', 'INTERPRETATION', 'RPT_DEMO_001', 'COMPLETED', @care_demo_now - 2 * @care_demo_day, TRUE,
     JSON_OBJECT('item_name', '血常规（演示）', 'abnormal_items', JSON_ARRAY(),
       'interpretation_patient', '这份虚构报告用于演示如何阅读检验指标和参考范围。',
       'suggestions', '真实检验结果请由医生结合就诊情况解读。', 'review_reminder', '演示资料不用于诊疗。')),
    ('P10001', 'EXAM', 'RPT_DEMO_002', 'COMPLETED', @care_demo_now - 4 * @care_demo_day, TRUE,
     JSON_OBJECT('item_name', '电解质检验（演示）', 'type', '检验', 'doctor_name', '王建国',
       'completed_at_ms', @care_demo_now - 4 * @care_demo_day,
       'result', '血钾(K)：演示数值，参考范围见演示报告，危急')),
    ('P10001', 'INTERPRETATION', 'RPT_DEMO_002', 'COMPLETED', @care_demo_now - 4 * @care_demo_day, TRUE,
     JSON_OBJECT('item_name', '电解质检验（演示）',
       'abnormal_items', JSON_ARRAY(JSON_OBJECT('name', '血钾', 'value', '演示数值', 'reference', '见演示报告', 'status', '演示异常')),
       'interpretation_patient', '本虚构报告演示预警信息的展示方式。',
       'suggestions', '真实预警请按照医院通知及时联系医务人员。', 'review_reminder', '演示资料不用于诊疗。')),
    ('P10001', 'EXAM', 'RPT_DEMO_003', 'PENDING', @care_demo_now - @care_demo_day, TRUE,
     JSON_OBJECT('item_name', '肝功能检验（演示）', 'type', '检验', 'doctor_name', '王建国')),
    ('P10001', 'CRITICAL', 'ALRT_DEMO_001', 'PENDING', @care_demo_now - 4 * @care_demo_day, TRUE,
     JSON_OBJECT('examination_id', 'RPT_DEMO_002', 'critical_items', '血钾标记（演示）',
       'warning_level', '演示预警', 'doctor_name', '王建国', 'lab_remark', '此为虚构流程数据。')),
    ('P10001', 'CRITICAL', 'ALRT_DEMO_002', 'PROCESSED', @care_demo_now - 5 * @care_demo_day, TRUE,
     JSON_OBJECT('examination_id', 'RPT_DEMO_002', 'critical_items', '电解质预警记录（演示）',
       'warning_level', '演示预警', 'doctor_name', '王建国', 'doctor_remark', '演示流程已处理。')),
    ('P10001', 'PRESCRIPTION', 'RX_DEMO_001', 'DISPENSED', @care_demo_now - @care_demo_day, TRUE,
     JSON_OBJECT('doctor_name', '张文远', 'total_amount_cents', 1800, 'dispensed_at_ms', @care_demo_now - @care_demo_day,
       'drugs', JSON_ARRAY(JSON_OBJECT('name', '示范药品 A', 'specification', '演示规格', 'quantity', 1, 'unit', '盒', 'usage', '演示处方，不用于实际用药')))),
    ('P10001', 'GUIDE', 'RX_DEMO_001', 'COMPLETED', @care_demo_now - @care_demo_day, TRUE,
     JSON_OBJECT('patient_name', '张宁', 'patient_age', 34, 'patient_gender', '女', 'allergy_history', '演示记录',
       'diagnosis', '门诊用药指导流程（演示）', 'doctor_name', '张文远', 'source', 'DEMO_REVIEWED',
       'medications', JSON_ARRAY(JSON_OBJECT('name', '示范药品 A', 'specification', '演示规格', 'quantity', 1, 'unit', '盒',
         'usage', '演示处方，不用于实际用药', 'taking_time', '演示未设置', 'diet_restrictions', '演示未设置',
         'adverse_reactions', '演示未设置', 'precautions', '真实用药请遵医嘱', 'missed_dose', '真实用药请咨询药师')),
       'general_advice', JSON_ARRAY('本页演示阅读及打印用药说明。'), 'follow_up_advice', '实际复诊按医嘱安排。')),
    ('P10001', 'PRESCRIPTION', 'RX_DEMO_002', 'PENDING', @care_demo_now - 3 * @care_demo_day, TRUE,
     JSON_OBJECT('doctor_name', '李舒雅', 'total_amount_cents', 2300,
       'drugs', JSON_ARRAY(JSON_OBJECT('name', '示范药品 B', 'specification', '演示规格', 'quantity', 2, 'unit', '盒', 'usage', '演示处方，不用于实际用药')))),
    ('P10001', 'PRESCRIPTION', 'RX_DEMO_003', 'PENDING', @care_demo_now - 5 * @care_demo_day, TRUE,
     JSON_OBJECT('doctor_name', '赵明哲', 'total_amount_cents', 4200,
       'drugs', JSON_ARRAY(JSON_OBJECT('name', '示范药品 C', 'specification', '演示规格', 'quantity', 1, 'unit', '盒', 'usage', '演示处方，不用于实际用药')))),
    ('P10001', 'PRESCRIPTION', 'RX_DEMO_004', 'PENDING', @care_demo_now - 7 * @care_demo_day, TRUE,
     JSON_OBJECT('doctor_name', '王建国', 'total_amount_cents', 3200,
       'drugs', JSON_ARRAY(JSON_OBJECT('name', '示范药品 D', 'specification', '演示规格', 'quantity', 1, 'unit', '袋', 'usage', '演示处方，不用于实际用药')))),
    ('P10001', 'RECORD', 'REC_DEMO_001', 'COMPLETED', @care_demo_now - 2 * @care_demo_day, TRUE,
     JSON_OBJECT('patient_name', '张宁', 'doctor_name', '张文远', 'chief_complaint', '门诊复查（演示）',
       'present_illness', '查看近期检查记录。此为虚构病历。', 'past_history', '演示无补充记录',
       'physical_examination', '此样例不包含真实查体结果。', 'diagnosis', '门诊复查记录（演示）',
       'treatment', '展示检验记录和复诊记录的位置。')),
    ('P10001', 'RECORD', 'REC_DEMO_002', 'COMPLETED', @care_demo_now - 5 * @care_demo_day, TRUE,
     JSON_OBJECT('patient_name', '张宁', 'doctor_name', '李舒雅', 'chief_complaint', '皮肤科回访（演示）',
       'present_illness', '演示门诊记录与随访计划的阅读。', 'past_history', '演示无补充记录',
       'physical_examination', '此样例不包含真实查体结果。', 'diagnosis', '皮肤科回访记录（演示）',
       'treatment', '可在随访页面查看演示问卷。'))
ON DUPLICATE KEY UPDATE document_id = document_id;

INSERT INTO ai_triage_followup_plans (patient_id, id, disease, plan_type, created_at_ms, demo) VALUES
    ('P10001', 'FUP_DEMO_001', '门诊复查随访（演示）', '门诊复查', @care_demo_now - 2 * @care_demo_day, TRUE),
    ('P10001', 'FUP_DEMO_002', '皮肤科回访（演示）', '门诊回访', @care_demo_now - 5 * @care_demo_day, TRUE)
ON DUPLICATE KEY UPDATE id = id;

INSERT INTO ai_triage_followup_tasks (patient_id, id, plan_id, due_at_ms, created_at_ms) VALUES
    ('P10001', 'FUT_DEMO_001', 'FUP_DEMO_001', @care_demo_now - 60000, @care_demo_now - 2 * @care_demo_day),
    ('P10001', 'FUT_DEMO_002', 'FUP_DEMO_001', @care_demo_now + 3 * @care_demo_day, @care_demo_now - 2 * @care_demo_day),
    ('P10001', 'FUT_DEMO_003', 'FUP_DEMO_002', @care_demo_now - @care_demo_day, @care_demo_now - 5 * @care_demo_day)
ON DUPLICATE KEY UPDATE id = id;
