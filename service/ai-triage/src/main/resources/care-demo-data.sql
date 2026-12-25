-- The demo profile uses the joint gateway's seeded patient account (P10001).
SET @care_demo_now = UNIX_TIMESTAMP() * 1000;
SET @care_demo_day = 86400000;

INSERT INTO ai_triage_care_documents (patient_id, kind, document_id, status, created_at_ms, demo, body) VALUES
    -- RPT_DEMO_001 uses the adult reference intervals from WS/T 405-2012, with the female HGB interval.
    ('P10001', 'EXAM', 'RPT_DEMO_001', 'COMPLETED', @care_demo_now - 2 * @care_demo_day, TRUE,
     JSON_OBJECT('item_name', '血常规检查', 'type', '检验', 'doctor_name', '张文远',
       'completed_at_ms', @care_demo_now - 2 * @care_demo_day,
       'result', '白细胞(WBC)：6.0 ×10⁹/L，参考范围 3.5–9.5 ×10⁹/L，正常；血红蛋白(HGB)：144 g/L，参考范围 115–150 g/L，正常；血小板(PLT)：238 ×10⁹/L，参考范围 125–350 ×10⁹/L，正常')),
    ('P10001', 'INTERPRETATION', 'RPT_DEMO_001', 'COMPLETED', @care_demo_now - 2 * @care_demo_day, TRUE,
     JSON_OBJECT('item_name', '血常规检查', 'abnormal_items', JSON_ARRAY(),
       'interpretation_patient', '本报告列出的三项结果均在参考范围内。白细胞 6.0 ×10⁹/L，参与身体的免疫防御。血红蛋白 144 g/L，在成年女性参考范围内，主要负责运送氧气。血小板 238 ×10⁹/L，参与止血。以上解读仅针对本报告列出的三项指标。',
       'suggestions', '如果仍有持续发热、明显乏力或反复出血，请带上报告联系开单医生，由医生结合症状和其他检查判断。',
       'review_reminder', '如医生已安排复查，请按约定时间复查，并带上本次报告便于比较。正式检验以出具报告的实验室参考范围为准。')),
    -- RPT_DEMO_002 uses illustrative adult serum electrolyte reference intervals.
    ('P10001', 'EXAM', 'RPT_DEMO_002', 'COMPLETED', @care_demo_now - 4 * @care_demo_day, TRUE,
     JSON_OBJECT('item_name', '电解质检验', 'type', '检验', 'doctor_name', '王建国',
       'completed_at_ms', @care_demo_now - 4 * @care_demo_day,
       'result', '血钾(K)：6.2 mmol/L，参考范围 3.5–5.3 mmol/L，偏高；血钠(Na)：140 mmol/L，参考范围 137–147 mmol/L，正常；血氯(Cl)：104 mmol/L，参考范围 99–110 mmol/L，正常')),
    ('P10001', 'INTERPRETATION', 'RPT_DEMO_002', 'COMPLETED', @care_demo_now - 4 * @care_demo_day, TRUE,
     JSON_OBJECT('item_name', '电解质检验',
       'abnormal_items', JSON_ARRAY(JSON_OBJECT('name', '血钾', 'value', '6.2', 'unit', 'mmol/L', 'reference', '3.5–5.3 mmol/L', 'status', '偏高')),
       'interpretation_patient', '血钾 6.2 mmol/L，高于报告参考范围，正在等待接诊医生确认。钾与心脏和肌肉正常工作有关。血钠 140 mmol/L、血氯 104 mmol/L，均在本报告参考范围内。',
       'suggestions', '请尽快联系接诊医生核对血钾结果。若出现心悸、胸痛、晕厥或明显肌无力，请立即就医。',
       'review_reminder', '是否需要重新采血或做心电图，由接诊医生结合症状、用药和采样情况决定。')),
    ('P10001', 'EXAM', 'RPT_DEMO_003', 'PENDING', @care_demo_now - @care_demo_day, TRUE,
     JSON_OBJECT('item_name', '肝功能检验', 'type', '检验', 'doctor_name', '王建国')),
    ('P10001', 'CRITICAL', 'ALRT_DEMO_001', 'PENDING', @care_demo_now - 4 * @care_demo_day, TRUE,
     JSON_OBJECT('examination_id', 'RPT_DEMO_002',
       'critical_items', '血钾偏高，结果 6.2 mmol/L，参考范围 3.5–5.3 mmol/L。',
       'warning_level', '待医生复核', 'doctor_name', '王建国',
       'lab_remark', '检验科已核对血钾结果并通知接诊医生，正在等待医生确认后续安排。')),
    ('P10001', 'CRITICAL', 'ALRT_DEMO_002', 'PROCESSED', @care_demo_now - 5 * @care_demo_day, TRUE,
     JSON_OBJECT('examination_id', 'RPT_DEMO_002',
       'critical_items', '电解质标本复核，已核对样本标识和送检记录。',
       'warning_level', '已处理', 'doctor_name', '王建国',
       'lab_remark', '已完成样本标识与送检记录的核对，并将核对结果归档。',
       'doctor_remark', '已查阅标本复核记录。血钾偏高的后续安排见同一报告的待确认提醒。')),
    ('P10001', 'PRESCRIPTION', 'RX_DEMO_002', 'PENDING', @care_demo_now - 3 * @care_demo_day, TRUE,
     JSON_OBJECT('doctor_name', '李舒雅', 'total_amount_cents', 2300,
       'drugs', JSON_ARRAY(JSON_OBJECT('name', '氯雷他定片', 'specification', '10mg×10片', 'quantity', 1, 'unit', '盒', 'usage', '按处方医嘱执行')))),
    ('P10001', 'PRESCRIPTION', 'RX_DEMO_003', 'PENDING', @care_demo_now - 5 * @care_demo_day, TRUE,
     JSON_OBJECT('doctor_name', '赵明哲', 'total_amount_cents', 4200,
       'drugs', JSON_ARRAY(JSON_OBJECT('name', '复方甘草片', 'specification', '0.25g×100片', 'quantity', 1, 'unit', '瓶', 'usage', '按处方医嘱执行')))),
    ('P10001', 'PRESCRIPTION', 'RX_DEMO_004', 'PENDING', @care_demo_now - 7 * @care_demo_day, TRUE,
     JSON_OBJECT('doctor_name', '王建国', 'total_amount_cents', 3200,
       'drugs', JSON_ARRAY(JSON_OBJECT('name', '葡萄糖酸钙片', 'specification', '0.5g×60片', 'quantity', 1, 'unit', '瓶', 'usage', '按处方医嘱执行')))),
    ('P10001', 'RECORD', 'REC_DEMO_001', 'COMPLETED', @care_demo_now - 2 * @care_demo_day, TRUE,
     JSON_OBJECT('patient_name', '张宁', 'doctor_name', '张文远', 'chief_complaint', '近期检查结果复诊',
       'present_illness', '复诊时回顾近期检查项目和症状变化。', 'past_history', '2型糖尿病；青霉素过敏。',
       'physical_examination', '体温 36.6℃，脉搏 76次/分。', 'diagnosis', '门诊复查记录',
       'treatment', '展示检验记录和复诊记录的位置。')),
    ('P10001', 'RECORD', 'REC_DEMO_002', 'COMPLETED', @care_demo_now - 5 * @care_demo_day, TRUE,
     JSON_OBJECT('patient_name', '张宁', 'doctor_name', '李舒雅', 'chief_complaint', '皮肤症状复查',
       'present_illness', '复诊记录皮肤症状变化及随访安排。', 'past_history', '2型糖尿病；青霉素过敏。',
       'physical_examination', '皮肤及黏膜检查记录已归档。', 'diagnosis', '皮肤科复诊记录',
       'treatment', '按医嘱观察症状变化，并按预约安排复诊。'))
ON DUPLICATE KEY UPDATE status = VALUES(status), created_at_ms = VALUES(created_at_ms), demo = VALUES(demo), body = VALUES(body);

INSERT INTO ai_triage_followup_plans (patient_id, id, disease, plan_type, created_at_ms, demo) VALUES
    ('P10001', 'FUP_DEMO_001', '门诊复查随访', '门诊复查', @care_demo_now - 2 * @care_demo_day, TRUE),
    ('P10001', 'FUP_DEMO_002', '皮肤科回访', '门诊回访', @care_demo_now - 5 * @care_demo_day, TRUE)
ON DUPLICATE KEY UPDATE disease = VALUES(disease), plan_type = VALUES(plan_type), created_at_ms = VALUES(created_at_ms), demo = VALUES(demo);

-- A second account can be used to check that patient records are isolated by patient ID.
INSERT INTO ai_triage_patient_contact_profiles (patient_id, display_name, phone, avatar_media_id) VALUES
    ('P10001', '张宁', '000-0000-0001', ''),
    ('P10002', '李晨', '000-0000-0002', '')
ON DUPLICATE KEY UPDATE
    display_name = IF(display_name = '', VALUES(display_name), display_name),
    phone = IF(phone = '', VALUES(phone), phone);

INSERT INTO ai_triage_care_documents (patient_id, kind, document_id, status, created_at_ms, demo, body) VALUES
    ('P10002', 'EXAM', 'RPT_LI_001', 'COMPLETED', @care_demo_now - 2 * @care_demo_day, TRUE,
     JSON_OBJECT('item_name', '血常规检查', 'type', '检验', 'doctor_name', '李思妍',
       'completed_at_ms', @care_demo_now - 2 * @care_demo_day,
       'result', '白细胞(WBC)：6.4×10^9/L；血红蛋白(HGB)：132g/L；血小板(PLT)：248×10^9/L。')),
    ('P10002', 'INTERPRETATION', 'RPT_LI_001', 'COMPLETED', @care_demo_now - 2 * @care_demo_day, TRUE,
     JSON_OBJECT('item_name', '血常规检查', 'abnormal_items', JSON_ARRAY(),
       'interpretation_patient', '报告列出白细胞、血红蛋白和血小板等常见指标。',
       'suggestions', '请由接诊医生结合症状判断。', 'review_reminder', '检查结果以医院正式报告为准。')),
    ('P10002', 'EXAM', 'RPT_LI_002', 'COMPLETED', @care_demo_now - 5 * @care_demo_day, TRUE,
     JSON_OBJECT('item_name', '肝功能检查', 'type', '检验', 'doctor_name', '郑可欣',
       'completed_at_ms', @care_demo_now - 5 * @care_demo_day,
       'result', '丙氨酸氨基转移酶(ALT)：22U/L；天门冬氨酸氨基转移酶(AST)：20U/L；总胆红素：12μmol/L。')),
    ('P10002', 'INTERPRETATION', 'RPT_LI_002', 'COMPLETED', @care_demo_now - 5 * @care_demo_day, TRUE,
     JSON_OBJECT('item_name', '肝功能检查', 'abnormal_items', JSON_ARRAY(),
       'interpretation_patient', '报告列出肝功能常见检验项目及对应结果。',
       'suggestions', '请由医生结合个人情况解释。', 'review_reminder', '检查结果以医院正式报告为准。')),
    ('P10002', 'EXAM', 'RPT_LI_003', 'COMPLETED', @care_demo_now - 8 * @care_demo_day, TRUE,
     JSON_OBJECT('item_name', '甲状腺功能检查', 'type', '检验', 'doctor_name', '王嘉宁',
       'completed_at_ms', @care_demo_now - 8 * @care_demo_day,
       'result', '促甲状腺激素(TSH)：2.1mIU/L；游离甲状腺素(FT4)：15pmol/L。')),
    ('P10002', 'INTERPRETATION', 'RPT_LI_003', 'COMPLETED', @care_demo_now - 8 * @care_demo_day, TRUE,
     JSON_OBJECT('item_name', '甲状腺功能检查', 'abnormal_items', JSON_ARRAY(),
       'interpretation_patient', '报告列出促甲状腺激素和游离甲状腺素结果。',
       'suggestions', '请结合报告参考范围和医生意见判断。', 'review_reminder', '检查结果以医院正式报告为准。')),
    ('P10002', 'EXAM', 'RPT_LI_004', 'COMPLETED', @care_demo_now - 11 * @care_demo_day, TRUE,
     JSON_OBJECT('item_name', '腹部超声检查', 'type', '影像检查', 'doctor_name', '梁志远',
       'completed_at_ms', @care_demo_now - 11 * @care_demo_day,
       'result', '报告包含检查部位、影像所见和诊断提示。具体影像结论以正式报告为准。')),
    ('P10002', 'INTERPRETATION', 'RPT_LI_004', 'COMPLETED', @care_demo_now - 11 * @care_demo_day, TRUE,
     JSON_OBJECT('item_name', '腹部超声检查', 'abnormal_items', JSON_ARRAY(),
       'interpretation_patient', '报告摘要可结合影像所见查看详情。',
       'suggestions', '影像结果请由临床医生结合病情判断。', 'review_reminder', '检查结论以医院正式报告为准。')),
    ('P10002', 'EXAM', 'RPT_LI_005', 'PENDING', @care_demo_now - 60000, TRUE,
     JSON_OBJECT('item_name', '复查肝功能', 'type', '检验', 'doctor_name', '郑可欣',
       'instructions', '检查完成后，报告结果会显示在检查报告页面。')),
    ('P10002', 'CRITICAL', 'ALRT_LI_001', 'PROCESSED', @care_demo_now - 8 * @care_demo_day, TRUE,
     JSON_OBJECT('examination_id', 'RPT_LI_003', 'critical_items', '报告项目复核记录',
       'warning_level', '已处理', 'doctor_name', '王嘉宁', 'doctor_remark', '已完成报告复核记录。')),
    ('P10002', 'PRESCRIPTION', 'RX_LI_001', 'DISPENSED', @care_demo_now - 2 * @care_demo_day, TRUE,
     JSON_OBJECT('doctor_name', '李思妍', 'total_amount_cents', 2680, 'dispensed_at_ms', @care_demo_now - 2 * @care_demo_day,
       'drugs', JSON_ARRAY(
         JSON_OBJECT('name', '复合维生素片', 'specification', '0.5g×30片', 'quantity', 1, 'unit', '盒', 'usage', '按处方医嘱执行'),
         JSON_OBJECT('name', '人工泪液滴眼液', 'specification', '10mL/瓶', 'quantity', 1, 'unit', '瓶', 'usage', '按处方医嘱执行')))),
    ('P10002', 'GUIDE', 'RX_LI_001', 'COMPLETED', @care_demo_now - 2 * @care_demo_day, TRUE,
     JSON_OBJECT('patient_name', '李晨', 'patient_age', 41, 'patient_gender', '女', 'allergy_history', '暂无已登记过敏史',
       'diagnosis', '门诊用药指导', 'doctor_name', '李思妍', 'source', 'DEMO_REVIEWED',
       'medications', JSON_ARRAY(
         JSON_OBJECT('name', '复合维生素片', 'specification', '0.5g×30片', 'quantity', 1, 'unit', '盒', 'usage', '按处方医嘱执行',
           'taking_time', '按处方标签说明服用', 'diet_restrictions', '如有饮食限制请咨询医生或药师', 'adverse_reactions', '如出现不适请联系医生或药师',
           'precautions', '请核对药品说明和处方信息', 'missed_dose', '漏服处理请咨询医生或药师')),
       'general_advice', JSON_ARRAY('请按接诊医生开具的处方用药。'), 'follow_up_advice', '复诊时间以预约信息为准。')),
    ('P10002', 'PRESCRIPTION', 'RX_LI_002', 'DISPENSED', @care_demo_now - 8 * @care_demo_day, TRUE,
     JSON_OBJECT('doctor_name', '郑可欣', 'total_amount_cents', 1540, 'dispensed_at_ms', @care_demo_now - 8 * @care_demo_day,
       'drugs', JSON_ARRAY(JSON_OBJECT('name', '氯雷他定片', 'specification', '10mg×10片', 'quantity', 1, 'unit', '盒', 'usage', '按处方医嘱执行')))),
    ('P10002', 'GUIDE', 'RX_LI_002', 'COMPLETED', @care_demo_now - 8 * @care_demo_day, TRUE,
     JSON_OBJECT('patient_name', '李晨', 'patient_age', 41, 'patient_gender', '女', 'allergy_history', '暂无已登记过敏史',
       'diagnosis', '复诊处方用药指导', 'doctor_name', '郑可欣', 'source', 'DEMO_REVIEWED',
       'medications', JSON_ARRAY(JSON_OBJECT('name', '氯雷他定片', 'specification', '10mg×10片', 'quantity', 1, 'unit', '盒',
         'usage', '按处方医嘱执行', 'taking_time', '按处方标签说明服用', 'diet_restrictions', '如有饮食限制请咨询医生或药师',
         'adverse_reactions', '如出现不适请联系医生或药师', 'precautions', '请核对药品说明和处方信息', 'missed_dose', '漏服处理请咨询医生或药师')),
       'general_advice', JSON_ARRAY('请按接诊医生开具的处方用药。'), 'follow_up_advice', '复诊时间以预约信息为准。')),
    ('P10002', 'PRESCRIPTION', 'RX_LI_003', 'PENDING', @care_demo_now - 5 * @care_demo_day, TRUE,
     JSON_OBJECT('doctor_name', '梁志远', 'total_amount_cents', 1860,
       'drugs', JSON_ARRAY(JSON_OBJECT('name', '葡萄糖酸钙片', 'specification', '0.5g×60片', 'quantity', 1, 'unit', '瓶', 'usage', '待发药')))),
    ('P10002', 'PRESCRIPTION', 'RX_LI_004', 'PENDING', @care_demo_now - 11 * @care_demo_day, TRUE,
     JSON_OBJECT('doctor_name', '王嘉宁', 'total_amount_cents', 920,
       'drugs', JSON_ARRAY(JSON_OBJECT('name', '复合维生素片', 'specification', '0.5g×30片', 'quantity', 1, 'unit', '盒', 'usage', '待发药')))),
    ('P10002', 'RECORD', 'REC_LI_001', 'COMPLETED', @care_demo_now - 2 * @care_demo_day, TRUE,
     JSON_OBJECT('patient_name', '李晨', 'doctor_name', '李思妍', 'chief_complaint', '咽部不适与近期咳嗽复诊记录',
       'present_illness', '咽部不适数日，偶有咳嗽，复诊时查看症状变化和检查结果。',
       'past_history', '暂无已登记慢性病及药物过敏史。',
       'physical_examination', '体温 36.7℃，脉搏 78次/分。',
       'diagnosis', '上呼吸道症状复诊', 'treatment', '按医生建议观察症状变化，复诊安排以预约信息为准。')),
    ('P10002', 'RECORD', 'REC_LI_002', 'COMPLETED', @care_demo_now - 5 * @care_demo_day, TRUE,
     JSON_OBJECT('patient_name', '李晨', 'doctor_name', '郑可欣', 'chief_complaint', '复查近期胃部不适情况',
       'present_illness', '近期偶有上腹部不适，复诊时回顾饮食情况和相关检查结果。',
       'past_history', '暂无已登记慢性病及药物过敏史。',
       'physical_examination', '腹部查体记录已归档。',
       'diagnosis', '消化内科复诊记录', 'treatment', '如需检查准备，请查看对应项目的正式说明并咨询医生。')),
    ('P10002', 'RECORD', 'REC_LI_003', 'COMPLETED', @care_demo_now - 8 * @care_demo_day, TRUE,
     JSON_OBJECT('patient_name', '李晨', 'doctor_name', '王嘉宁', 'chief_complaint', '复核检查结果及后续安排',
       'present_illness', '复诊时回顾检查报告、症状变化和后续安排。',
       'past_history', '暂无已登记慢性病及药物过敏史。',
       'physical_examination', '生命体征已记录，详细查体见接诊记录。',
       'diagnosis', '门诊随诊记录', 'treatment', '正式诊疗安排以接诊医生开具的医嘱为准。')),
    ('P10002', 'RECORD', 'REC_LI_004', 'COMPLETED', @care_demo_now - 11 * @care_demo_day, TRUE,
     JSON_OBJECT('patient_name', '李晨', 'doctor_name', '梁志远', 'chief_complaint', '腹部超声检查结果复诊',
       'present_illness', '患者携带近期腹部超声报告复诊，咨询后续就诊安排。',
       'past_history', '暂无已登记慢性病及药物过敏史。',
       'physical_examination', '腹部查体记录已归档。',
       'diagnosis', '检查后复诊记录', 'treatment', '由医生结合真实检查报告决定下一步处理。')),
    ('P10002', 'RECORD', 'REC_LI_005', 'COMPLETED', @care_demo_now - 15 * @care_demo_day, TRUE,
     JSON_OBJECT('patient_name', '李晨', 'doctor_name', '李思妍', 'chief_complaint', '初诊信息登记',
       'present_illness', '初次就诊时登记主要症状、持续时间及近期变化。',
       'past_history', '暂无已登记慢性病及药物过敏史。',
       'physical_examination', '生命体征及查体内容见接诊记录。',
       'diagnosis', '初诊记录', 'treatment', '检查和用药安排以接诊医生意见为准。'))
ON DUPLICATE KEY UPDATE status = VALUES(status), created_at_ms = VALUES(created_at_ms), demo = VALUES(demo), body = VALUES(body);

INSERT INTO ai_triage_followup_plans (patient_id, id, disease, plan_type, created_at_ms, demo) VALUES
    ('P10002', 'FUP_LI_001', '门诊复查', '症状与检查回访', @care_demo_now - 2 * @care_demo_day, TRUE),
    ('P10002', 'FUP_LI_002', '消化内科复诊', '复查准备回访', @care_demo_now - 8 * @care_demo_day, TRUE),
    ('P10002', 'FUP_LI_003', '用药情况记录', '用药与不适反馈', @care_demo_now - 15 * @care_demo_day, TRUE)
ON DUPLICATE KEY UPDATE disease = VALUES(disease), plan_type = VALUES(plan_type), created_at_ms = VALUES(created_at_ms), demo = VALUES(demo);

INSERT INTO ai_triage_followup_tasks (patient_id, id, plan_id, due_at_ms, created_at_ms, submitted_at_ms, answers) VALUES
    ('P10002', 'FUT_LI_001', 'FUP_LI_001', @care_demo_now - @care_demo_day, @care_demo_now - 2 * @care_demo_day,
       @care_demo_now - @care_demo_day,
       JSON_OBJECT('recovery', '无明显变化', 'temperature', '', 'symptoms', '近期症状无明显变化。', 'medicine', '按正式医嘱记录', 'wound', '不适用')),
    ('P10002', 'FUT_LI_002', 'FUP_LI_001', @care_demo_now + 3 * @care_demo_day, @care_demo_now - 2 * @care_demo_day,
       NULL, NULL),
    ('P10002', 'FUT_LI_003', 'FUP_LI_002', @care_demo_now - 4 * @care_demo_day, @care_demo_now - 8 * @care_demo_day,
       @care_demo_now - 4 * @care_demo_day,
       JSON_OBJECT('recovery', '已按计划复诊', 'temperature', '', 'symptoms', '已完成复诊并登记检查事项。', 'medicine', '未记录', 'wound', '不适用')),
    ('P10002', 'FUT_LI_004', 'FUP_LI_002', @care_demo_now + 4 * @care_demo_day, @care_demo_now - 8 * @care_demo_day,
       NULL, NULL),
    ('P10002', 'FUT_LI_005', 'FUP_LI_003', @care_demo_now - 10 * @care_demo_day, @care_demo_now - 15 * @care_demo_day,
       @care_demo_now - 10 * @care_demo_day,
       JSON_OBJECT('recovery', '平稳', 'temperature', '', 'symptoms', '近期情况平稳，按计划继续观察。', 'medicine', '按正式医嘱记录', 'wound', '不适用')),
    ('P10002', 'FUT_LI_006', 'FUP_LI_003', @care_demo_now + 6 * @care_demo_day, @care_demo_now - 15 * @care_demo_day,
       NULL, NULL)
ON DUPLICATE KEY UPDATE due_at_ms = VALUES(due_at_ms), created_at_ms = VALUES(created_at_ms), submitted_at_ms = VALUES(submitted_at_ms), answers = VALUES(answers);

INSERT INTO ai_triage_followup_tasks (patient_id, id, plan_id, due_at_ms, created_at_ms) VALUES
    ('P10001', 'FUT_DEMO_001', 'FUP_DEMO_001', @care_demo_now - 60000, @care_demo_now - 2 * @care_demo_day),
    ('P10001', 'FUT_DEMO_002', 'FUP_DEMO_001', @care_demo_now + 3 * @care_demo_day, @care_demo_now - 2 * @care_demo_day),
    ('P10001', 'FUT_DEMO_003', 'FUP_DEMO_002', @care_demo_now - @care_demo_day, @care_demo_now - 5 * @care_demo_day)
ON DUPLICATE KEY UPDATE id = id;

-- Additional complete demo records used by the health timeline and detail pages.
INSERT INTO ai_triage_care_documents (patient_id, kind, document_id, status, created_at_ms, demo, body) VALUES
    ('P10001', 'EXAM', 'RPT_DEMO_004', 'COMPLETED', @care_demo_now - 6 * @care_demo_day, TRUE,
     JSON_OBJECT('item_name', '肾功能检查', 'type', '检验', 'doctor_name', '孙睿哲',
       'completed_at_ms', @care_demo_now - 6 * @care_demo_day,
       'result', '肌酐(Cr)：72μmol/L，参考范围 44–106，正常；尿素氮(BUN)：4.8mmol/L，参考范围 2.9–8.2，正常；估算肾小球滤过率(eGFR)：98mL/min，参考范围 >90，正常')),
    ('P10001', 'INTERPRETATION', 'RPT_DEMO_004', 'COMPLETED', @care_demo_now - 6 * @care_demo_day, TRUE,
     JSON_OBJECT('item_name', '肾功能检查', 'abnormal_items', JSON_ARRAY(),
       'interpretation_patient', '肌酐、尿素氮和估算肾小球滤过率均已列入报告。',
       'suggestions', '请由医生结合既往病史、用药和临床情况判断。', 'review_reminder', '检查结果以医院正式报告为准。')),
    ('P10001', 'EXAM', 'RPT_DEMO_005', 'COMPLETED', @care_demo_now - 9 * @care_demo_day, TRUE,
     JSON_OBJECT('item_name', '心电图检查', 'type', '心电图', 'doctor_name', '王嘉宁',
       'completed_at_ms', @care_demo_now - 9 * @care_demo_day,
       'result', '心率：72次/分，参考范围 60–100，正常；PR间期：160ms，参考范围 120–200，正常；QRS时限：88ms，参考范围 <120，正常；QTc：414ms，参考范围 <450，正常')),
    ('P10001', 'INTERPRETATION', 'RPT_DEMO_005', 'COMPLETED', @care_demo_now - 9 * @care_demo_day, TRUE,
     JSON_OBJECT('item_name', '心电图检查', 'abnormal_items', JSON_ARRAY(),
       'interpretation_patient', '报告包含心率、PR间期、QRS时限和QTc等项目。',
       'suggestions', '心电图需要由医生结合症状和病史判读。', 'review_reminder', '检查结论以医院正式报告为准。')),
    ('P10001', 'EXAM', 'RPT_DEMO_006', 'COMPLETED', @care_demo_now - 12 * @care_demo_day, TRUE,
     JSON_OBJECT('item_name', '尿常规检查', 'type', '检验', 'doctor_name', '孙睿哲',
       'completed_at_ms', @care_demo_now - 12 * @care_demo_day,
       'result', '尿蛋白：阴性，参考范围 阴性，正常；尿糖：阴性，参考范围 阴性，正常；白细胞：0–2个/HP，参考范围 0–5，正常；红细胞：0–1个/HP，参考范围 0–3，正常')),
    ('P10001', 'INTERPRETATION', 'RPT_DEMO_006', 'COMPLETED', @care_demo_now - 12 * @care_demo_day, TRUE,
     JSON_OBJECT('item_name', '尿常规检查', 'abnormal_items', JSON_ARRAY(),
       'interpretation_patient', '报告列出尿蛋白、尿糖、白细胞和红细胞等检查项目。',
       'suggestions', '请以医院报告及医生解释为准。', 'review_reminder', '检查结果以医院正式报告为准。')),
    ('P10001', 'EXAM', 'RPT_DEMO_007', 'PENDING', @care_demo_now - 60000, TRUE,
     JSON_OBJECT('item_name', '复查血常规', 'type', '检验', 'doctor_name', '陈明远',
       'instructions', '检查完成后，报告结果会显示在本页。')),
    ('P10001', 'PRESCRIPTION', 'RX_DEMO_006', 'PENDING', @care_demo_now - 8 * @care_demo_day, TRUE,
     JSON_OBJECT('doctor_name', '王嘉宁', 'total_amount_cents', 1560,
       'drugs', JSON_ARRAY(JSON_OBJECT('name', '葡萄糖酸钙片', 'specification', '0.5g×60片', 'quantity', 1, 'unit', '瓶', 'usage', '待发药')))),
    ('P10001', 'PRESCRIPTION', 'RX_DEMO_007', 'PENDING', @care_demo_now - 11 * @care_demo_day, TRUE,
     JSON_OBJECT('doctor_name', '孙睿哲', 'total_amount_cents', 3120,
       'drugs', JSON_ARRAY(JSON_OBJECT('name', '复合维生素片', 'specification', '0.5g×30片', 'quantity', 1, 'unit', '盒', 'usage', '待发药')))),
    ('P10001', 'RECORD', 'REC_DEMO_003', 'COMPLETED', @care_demo_now - 6 * @care_demo_day, TRUE,
     JSON_OBJECT('patient_name', '张宁', 'doctor_name', '孙睿哲', 'chief_complaint', '复查血压与近期用药情况',
       'present_illness', '近期总体平稳，偶有头晕；已完成肾功能检查。',
       'past_history', '2型糖尿病；青霉素过敏。',
       'physical_examination', '体温 36.6℃，脉搏 76次/分。',
       'diagnosis', '慢病复查记录',
       'treatment', '按医生建议记录家庭监测情况，并根据预约完成后续检查。')),
    ('P10001', 'RECORD', 'REC_DEMO_004', 'COMPLETED', @care_demo_now - 9 * @care_demo_day, TRUE,
     JSON_OBJECT('patient_name', '张宁', 'doctor_name', '王嘉宁', 'chief_complaint', '胸闷情况复诊记录',
       'present_illness', '患者描述偶有短暂胸闷，未诉持续胸痛或呼吸困难。',
       'past_history', '2型糖尿病；青霉素过敏。',
       'physical_examination', '生命体征平稳。',
       'diagnosis', '门诊复查记录',
       'treatment', '真实症状请及时由医生评估；出现急症请拨打 120。')),
    ('P10001', 'RECORD', 'REC_DEMO_005', 'COMPLETED', @care_demo_now - 12 * @care_demo_day, TRUE,
     JSON_OBJECT('patient_name', '张宁', 'doctor_name', '孙睿哲', 'chief_complaint', '近期血糖记录复核',
       'present_illness', '患者携带家庭监测记录复诊，并回顾近期检查结果。',
       'past_history', '2型糖尿病；青霉素过敏。',
       'physical_examination', '未提供真实体格检查数据。',
       'diagnosis', '复诊资料核对',
       'treatment', '复诊时请携带真实检查报告和正在使用的药物清单。')),
    ('P10001', 'RECORD', 'REC_DEMO_006', 'COMPLETED', @care_demo_now - 15 * @care_demo_day, TRUE,
     JSON_OBJECT('patient_name', '张宁', 'doctor_name', '陈明远', 'chief_complaint', '慢病管理随访',
       'present_illness', '患者按计划复诊，核对既往检查、症状和用药记录。',
       'past_history', '慢性病随诊记录。',
       'physical_examination', '生命体征平稳。',
       'diagnosis', '慢病管理门诊记录',
       'treatment', '持续记录症状与用药变化，如有异常及时联系接诊医生。'))
ON DUPLICATE KEY UPDATE status = VALUES(status), created_at_ms = VALUES(created_at_ms), demo = VALUES(demo), body = VALUES(body);

INSERT INTO ai_triage_followup_plans (patient_id, id, disease, plan_type, created_at_ms, demo) VALUES
    ('P10001', 'FUP_DEMO_003', '慢病复查', '用药与指标回访', @care_demo_now - 12 * @care_demo_day, TRUE),
    ('P10001', 'FUP_DEMO_004', '术后恢复观察', '恢复情况回访', @care_demo_now - 18 * @care_demo_day, TRUE)
ON DUPLICATE KEY UPDATE disease = VALUES(disease), plan_type = VALUES(plan_type), created_at_ms = VALUES(created_at_ms), demo = VALUES(demo);

INSERT INTO ai_triage_followup_tasks (patient_id, id, plan_id, due_at_ms, created_at_ms, submitted_at_ms, answers) VALUES
    ('P10001', 'FUT_DEMO_004', 'FUP_DEMO_003', @care_demo_now - 10 * @care_demo_day, @care_demo_now - 12 * @care_demo_day,
       @care_demo_now - 10 * @care_demo_day,
       JSON_OBJECT('recovery', '略有好转', 'temperature', '36.6', 'symptoms', '近期总体平稳，按计划复诊。', 'medicine', '按时服药', 'wound', '无')),
    ('P10001', 'FUT_DEMO_005', 'FUP_DEMO_003', @care_demo_now - 3 * @care_demo_day, @care_demo_now - 12 * @care_demo_day,
       NULL, NULL),
    ('P10001', 'FUT_DEMO_006', 'FUP_DEMO_004', @care_demo_now - 2 * @care_demo_day, @care_demo_now - 18 * @care_demo_day,
       NULL, NULL),
    ('P10001', 'FUT_DEMO_007', 'FUP_DEMO_004', @care_demo_now + 5 * @care_demo_day, @care_demo_now - 18 * @care_demo_day,
       NULL, NULL)
ON DUPLICATE KEY UPDATE due_at_ms = VALUES(due_at_ms), created_at_ms = VALUES(created_at_ms), submitted_at_ms = VALUES(submitted_at_ms), answers = VALUES(answers);

-- Dispensed demo prescriptions and their medication guides for P10001.
-- The medication item is shared by each prescription and its guide so the product and directions match.
-- RX_DEMO_001: https://dailymed.nlm.nih.gov/dailymed/drugInfo.cfm?setid=660ac9df-f1b1-4c89-94dd-9fae0a013f3c
-- Loratadine missed-dose guidance: https://medlineplus.gov/druginfo/meds/a697038.html
-- RX_DEMO_005: https://dailymed.nlm.nih.gov/dailymed/drugInfo.cfm?setid=1622f694-4d63-4c56-8737-fae31f0ecfb7
-- RX_DEMO_008: https://dailymed.nlm.nih.gov/dailymed/drugInfo.cfm?setid=1a665e64-9f30-be37-4a83-38789f1f1e89
-- RX_DEMO_009: https://dailymed.nlm.nih.gov/dailymed/drugInfo.cfm?setid=751fb85f-6683-4b0a-a650-324d4a74c5de
SET @care_demo_claritin = JSON_OBJECT(
    'name', '氯雷他定片（Claritin）', 'specification', '10 mg/片', 'quantity', 1, 'unit', '盒',
    'usage', '成人口服，每次 1 片，每天 1 次，24 小时内最多 1 片。说明书没有规定固定疗程，症状持续时请咨询医生或药师。');
SET @care_demo_tylenol = JSON_OBJECT(
    'name', '对乙酰氨基酚片（Tylenol Regular Strength）', 'specification', '325 mg/片，100 片/瓶', 'quantity', 1, 'unit', '瓶',
    'usage', '成人有症状时口服 2 片，必要时每隔 4–6 小时可再服一次，24 小时内最多 10 片。除非医生另有指示，止痛使用不超过 10 天。');
SET @care_demo_advil = JSON_OBJECT(
    'name', '布洛芬包衣片（Advil）', 'specification', '200 mg/片，24 片/瓶', 'quantity', 1, 'unit', '瓶',
    'usage', '成人有症状时口服 1 片，必要时每隔 4–6 小时可再服一次，24 小时内最多 6 片。使用最低有效剂量，疼痛持续超过 10 天应停用并就医。');
SET @care_demo_systane = JSON_OBJECT(
    'name', '聚乙二醇丙二醇滴眼液（Systane Ultra 无防腐剂）', 'specification', '10 mL/瓶，0.4%/0.3%', 'quantity', 1, 'unit', '瓶',
    'usage', '仅用于眼部。眼干时摇匀，向不适的眼睛滴 1–2 滴，再眨眼。按需使用，症状持续超过 72 小时应停用并咨询医生。');

INSERT INTO ai_triage_care_documents (patient_id, kind, document_id, status, created_at_ms, demo, body) VALUES
    ('P10001', 'PRESCRIPTION', 'RX_DEMO_001', 'DISPENSED', @care_demo_now - @care_demo_day, TRUE,
     JSON_OBJECT('doctor_name', '张文远', 'total_amount_cents', 1800, 'dispensed_at_ms', @care_demo_now - @care_demo_day,
       'drugs', JSON_ARRAY(CAST(@care_demo_claritin AS JSON)))),
    ('P10001', 'GUIDE', 'RX_DEMO_001', 'COMPLETED', @care_demo_now - @care_demo_day, TRUE,
     JSON_OBJECT('patient_name', '张宁', 'patient_age', 23, 'patient_gender', '女', 'allergy_history', '青霉素（档案登记）',
       'diagnosis', '过敏性鼻炎用药示例', 'doctor_name', '张文远', 'source', 'DEMO_REVIEWED',
       'medications', JSON_ARRAY(JSON_MERGE_PATCH(@care_demo_claritin, JSON_OBJECT(
         'taking_time', '每天固定在方便记住的时间服用，可随餐或空腹。',
         'diet_restrictions', '说明书未要求特殊饮食。',
         'adverse_reactions', '可出现头痛、嗜睡或乏力，超过推荐剂量更容易嗜睡。',
         'precautions', '对本品成分过敏者勿用。有肝病或肾病者，请先咨询医生。',
         'missed_dose', '想起时补服。若已接近下一次，只服下一次的剂量，不要加倍。'))),
       'general_advice', JSON_ARRAY(),
       'follow_up_advice', '症状持续或加重时咨询医生。出现呼吸困难或面唇肿胀时立即就医。')),
    ('P10001', 'PRESCRIPTION', 'RX_DEMO_005', 'DISPENSED', @care_demo_now - 6 * @care_demo_day, TRUE,
     JSON_OBJECT('doctor_name', '孙睿哲', 'total_amount_cents', 2680, 'dispensed_at_ms', @care_demo_now - 6 * @care_demo_day,
       'drugs', JSON_ARRAY(CAST(@care_demo_tylenol AS JSON)))),
    ('P10001', 'GUIDE', 'RX_DEMO_005', 'COMPLETED', @care_demo_now - 6 * @care_demo_day, TRUE,
     JSON_OBJECT('patient_name', '张宁', 'patient_age', 23, 'patient_gender', '女', 'allergy_history', '青霉素（档案登记）',
       'diagnosis', '短期轻度头痛用药示例', 'doctor_name', '孙睿哲', 'source', 'DEMO_REVIEWED',
       'medications', JSON_ARRAY(JSON_MERGE_PATCH(@care_demo_tylenol, JSON_OBJECT(
         'taking_time', '有症状时按需服用，说明书没有要求固定在饭前或饭后服用。',
         'diet_restrictions', '服药期间避免饮酒。经常饮酒或有肝病者，用药前请咨询医生。',
         'adverse_reactions', '出现皮疹、皮肤发红或水疱时立即停用并就医。过量可导致严重肝损伤。',
         'precautions', '先核对感冒药和止痛药成分，避免与其他含对乙酰氨基酚的药品合用。',
         'missed_dose', '本例为按需用药，症状已经缓解时无需补服。'))),
       'general_advice', JSON_ARRAY(),
       'follow_up_advice', '疼痛加重或持续超过 10 天，请停用并咨询医生。怀疑过量时应立即就医。')),
    ('P10001', 'PRESCRIPTION', 'RX_DEMO_008', 'DISPENSED', @care_demo_now - 14 * @care_demo_day, TRUE,
     JSON_OBJECT('doctor_name', '赵明哲', 'total_amount_cents', 2490, 'dispensed_at_ms', @care_demo_now - 14 * @care_demo_day,
       'drugs', JSON_ARRAY(CAST(@care_demo_advil AS JSON)))),
    ('P10001', 'GUIDE', 'RX_DEMO_008', 'COMPLETED', @care_demo_now - 14 * @care_demo_day, TRUE,
     JSON_OBJECT('patient_name', '张宁', 'patient_age', 23, 'patient_gender', '女', 'allergy_history', '青霉素（档案登记）',
       'diagnosis', '短期肌肉疼痛用药示例', 'doctor_name', '赵明哲', 'source', 'DEMO_REVIEWED',
       'medications', JSON_ARRAY(JSON_MERGE_PATCH(@care_demo_advil, JSON_OBJECT(
         'taking_time', '有症状时按需服用，胃部不适时可随食物或牛奶服用。',
         'diet_restrictions', '服用期间避免饮酒，经常饮酒者用前咨询医生。',
         'adverse_reactions', '可能有胃部不适。若出现黑便、呕血或晕厥，立即停用并就医。',
         'precautions', '避免合用其他非甾体抗炎止痛药。有胃溃疡、肾病、心脏病或高血压病史，或正在服用抗凝药时，用前咨询医生。',
         'missed_dose', '本例为按需用药，漏服无需补。若仍有症状，按下一次允许的时间服用。'))),
       'general_advice', JSON_ARRAY(),
       'follow_up_advice', '疼痛加重、持续超过 10 天或出现新的症状时，停用并咨询医生。')),
    ('P10001', 'PRESCRIPTION', 'RX_DEMO_009', 'DISPENSED', @care_demo_now - 10 * @care_demo_day, TRUE,
     JSON_OBJECT('doctor_name', '王建国', 'total_amount_cents', 3800, 'dispensed_at_ms', @care_demo_now - 10 * @care_demo_day,
       'drugs', JSON_ARRAY(CAST(@care_demo_systane AS JSON)))),
    ('P10001', 'GUIDE', 'RX_DEMO_009', 'COMPLETED', @care_demo_now - 10 * @care_demo_day, TRUE,
     JSON_OBJECT('patient_name', '张宁', 'patient_age', 23, 'patient_gender', '女', 'allergy_history', '青霉素（档案登记）',
       'diagnosis', '眼干护理用药示例', 'doctor_name', '王建国', 'source', 'DEMO_REVIEWED',
       'medications', JSON_ARRAY(JSON_MERGE_PATCH(@care_demo_systane, JSON_OBJECT(
         'taking_time', '眼干时按需使用，开瓶时弃去挤出的第一滴。滴完后盖紧瓶盖。',
         'diet_restrictions', '眼部外用，无餐前餐后要求。',
         'adverse_reactions', '出现眼痛、视力变化、眼红或刺激持续时，停用并咨询医生。',
         'precautions', '瓶嘴不要碰到眼睛或其他表面。药液变色或浑浊时勿用，开封 90 天后弃去。',
         'missed_dose', '按需使用。没有眼干症状时无需补滴。'))),
       'general_advice', JSON_ARRAY(),
       'follow_up_advice', '症状加重或超过 72 小时仍未改善，应停用并咨询医生。'))
ON DUPLICATE KEY UPDATE body = CASE
    WHEN NOT ai_triage_care_documents.demo THEN ai_triage_care_documents.body
    WHEN ai_triage_care_documents.kind = 'PRESCRIPTION' THEN
        JSON_SET(VALUES(body), '$.dispensed_at_ms', ai_triage_care_documents.created_at_ms)
    ELSE VALUES(body)
END;
