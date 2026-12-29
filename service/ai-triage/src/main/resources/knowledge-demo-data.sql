-- Fictional demo procedures. Insert only once so redeploys preserve staff revisions.
INSERT INTO ai_triage_knowledge_articles (article_id, latest_version, published_version, demo)
SELECT 'KN_DEMO_FIRST_VISIT', 1, 1, TRUE
WHERE NOT EXISTS (SELECT 1 FROM ai_triage_knowledge_articles WHERE article_id = 'KN_DEMO_FIRST_VISIT');
INSERT INTO ai_triage_knowledge_articles (article_id, latest_version, published_version, demo)
SELECT 'KN_DEMO_HOURS', 1, 1, TRUE
WHERE NOT EXISTS (SELECT 1 FROM ai_triage_knowledge_articles WHERE article_id = 'KN_DEMO_HOURS');
INSERT INTO ai_triage_knowledge_articles (article_id, latest_version, published_version, demo)
SELECT 'KN_DEMO_EXAM', 1, 1, TRUE
WHERE NOT EXISTS (SELECT 1 FROM ai_triage_knowledge_articles WHERE article_id = 'KN_DEMO_EXAM');
INSERT INTO ai_triage_knowledge_articles (article_id, latest_version, published_version, demo)
SELECT 'KN_DEMO_REPORT', 1, 1, TRUE
WHERE NOT EXISTS (SELECT 1 FROM ai_triage_knowledge_articles WHERE article_id = 'KN_DEMO_REPORT');
INSERT INTO ai_triage_knowledge_articles (article_id, latest_version, published_version, demo)
SELECT 'KN_DEMO_LOCATION', 1, 1, TRUE
WHERE NOT EXISTS (SELECT 1 FROM ai_triage_knowledge_articles WHERE article_id = 'KN_DEMO_LOCATION');

INSERT INTO ai_triage_knowledge_versions
    (article_id, version_no, status, category, question, answer, campus, source_title, source_note, updated_at_ms, updated_by, reviewed_by)
SELECT 'KN_DEMO_FIRST_VISIT', 1, 'PUBLISHED', 'FIRST_VISIT', '初诊要带什么材料？',
    '演示院区首次门诊请准备身份证明、预约凭证和已有病历或报告。实际材料以就诊医院的通知为准。',
    '演示院区', '演示门诊初诊须知', '虚构的门诊服务说明，用于课程演示。真实就诊请查询预约医院的须知。', 1797609600000, 'demo-editor', 'DOC_DEMO_001'
WHERE NOT EXISTS (SELECT 1 FROM ai_triage_knowledge_versions WHERE article_id = 'KN_DEMO_FIRST_VISIT' AND version_no = 1);

INSERT INTO ai_triage_knowledge_versions
    (article_id, version_no, status, category, question, answer, campus, source_title, source_note, updated_at_ms, updated_by, reviewed_by)
SELECT 'KN_DEMO_HOURS', 1, 'PUBLISHED', 'SERVICE_HOURS', '门诊服务几点开门、几点关门？',
    '本地演示医院临时实行 24 小时开放，全天均可进行预约当日报到。此设置仅用于测试。',
    '演示院区', '本地演示医院 24 小时测试开放说明', '临时测试设置：本地演示医院全天开放，预约仍须在预约日期当日报到。', 1797609600000, 'demo-editor', 'DOC_DEMO_001'
WHERE NOT EXISTS (SELECT 1 FROM ai_triage_knowledge_versions WHERE article_id = 'KN_DEMO_HOURS' AND version_no = 1);

UPDATE ai_triage_knowledge_versions
   SET answer = '本地演示医院临时实行 24 小时开放，全天均可进行预约当日报到。此设置仅用于测试。',
       source_title = '本地演示医院 24 小时测试开放说明',
       source_note = '临时测试设置：本地演示医院全天开放，预约仍须在预约日期当日报到。'
 WHERE article_id = 'KN_DEMO_HOURS' AND version_no = 1 AND updated_by = 'demo-editor'
   AND EXISTS (SELECT 1 FROM ai_triage_knowledge_articles a
                WHERE a.article_id = ai_triage_knowledge_versions.article_id
                  AND a.demo = TRUE AND a.latest_version = 1 AND a.published_version = 1);

INSERT INTO ai_triage_knowledge_versions
    (article_id, version_no, status, category, question, answer, campus, exam_name, source_title, source_note, updated_at_ms, updated_by, reviewed_by)
SELECT 'KN_DEMO_EXAM', 1, 'PUBLISHED', 'EXAM_PREPARATION', '预约 CT 前要确认哪些注意事项？',
    '先打开检查单，核对 CT 的具体项目及准备要求。是否空腹要以本次检查单和检查科室的通知为准，如有疑问请联系检查科室确认。',
    '演示院区', 'CT', '演示 CT 检查单准备要求说明', '课程演示仅展示查看检查单、联系检查科室的流程。检查类型和个人情况会影响具体准备要求。', 1797609600000, 'demo-editor', 'DOC_DEMO_001'
WHERE NOT EXISTS (SELECT 1 FROM ai_triage_knowledge_versions WHERE article_id = 'KN_DEMO_EXAM' AND version_no = 1);

INSERT INTO ai_triage_knowledge_versions
    (article_id, version_no, status, category, question, answer, campus, source_title, source_note, navigation_location_id, updated_at_ms, updated_by, reviewed_by)
SELECT 'KN_DEMO_REPORT', 1, 'PUBLISHED', 'REPORT_PICKUP', '检查报告去哪里领取？',
    '报告完成后可以在患者端「检查报告」查看。演示院区的线下领取点为影像等候区附近的「报告领取」。',
    '演示院区', '演示报告领取指引', '虚构的取报告地点。实际线下领取位置以检查回执或医院通知为准。', 'report', 1797609600000, 'demo-editor', 'DOC_DEMO_001'
WHERE NOT EXISTS (SELECT 1 FROM ai_triage_knowledge_versions WHERE article_id = 'KN_DEMO_REPORT' AND version_no = 1);

INSERT INTO ai_triage_knowledge_versions
    (article_id, version_no, status, category, question, answer, campus, source_title, source_note, navigation_location_id, updated_at_ms, updated_by, reviewed_by)
SELECT 'KN_DEMO_LOCATION', 1, 'PUBLISHED', 'LOCATION', '门诊楼怎么走？',
    '从演示院区主入口进门后直行到门诊大厅，再按大厅的科室指引前往相应区域。',
    '演示院区', '演示院内导航地图', '基于课程演示的虚构地图。实际就诊时请核对预约院区及现场指引。', 'lobby', 1797609600000, 'demo-editor', 'DOC_DEMO_001'
WHERE NOT EXISTS (SELECT 1 FROM ai_triage_knowledge_versions WHERE article_id = 'KN_DEMO_LOCATION' AND version_no = 1);

-- Fictional feedback on the original published versions. Reserved patient IDs keep
-- these rows separate from feedback submitted through the patient app.
INSERT INTO ai_triage_knowledge_feedback
    (article_id, version_no, patient_id, helpful, reason, updated_at_ms)
SELECT sample.article_id, version.version_no, sample.patient_id, sample.helpful,
       sample.reason, version.updated_at_ms + sample.hours_after_publish * 3600000
FROM (
    SELECT 'KN_DEMO_EXAM' AS article_id, 'KN_FEEDBACK_DEMO_01' AS patient_id, TRUE AS helpful,
           '知道要先核对自己那张检查单，避免弄错准备要求。' AS reason, 9 AS hours_after_publish
    UNION ALL SELECT 'KN_DEMO_EXAM', 'KN_FEEDBACK_DEMO_02', FALSE, '希望补充在哪里能找到检查科室的联系方式。', 27
    UNION ALL SELECT 'KN_DEMO_EXAM', 'KN_FEEDBACK_DEMO_03', TRUE, '看完能分清先核对项目，再确认准备事项。', 49
    UNION ALL SELECT 'KN_DEMO_EXAM', 'KN_FEEDBACK_DEMO_04', TRUE, '指出了应该查看哪张单子，找起来方便。', 56
    UNION ALL SELECT 'KN_DEMO_FIRST_VISIT', 'KN_FEEDBACK_DEMO_01', TRUE, '材料写得清楚，出门前可以挨个核对。', 7
    UNION ALL SELECT 'KN_DEMO_FIRST_VISIT', 'KN_FEEDBACK_DEMO_02', TRUE, '提醒我把之前的检查报告也一起带上。', 23
    UNION ALL SELECT 'KN_DEMO_FIRST_VISIT', 'KN_FEEDBACK_DEMO_03', FALSE, '想知道替家人办理初诊还要带什么材料。', 46
    UNION ALL SELECT 'KN_DEMO_FIRST_VISIT', 'KN_FEEDBACK_DEMO_04', TRUE, '预约凭证和以前的病历都单独提到了，容易核对。', 58
    UNION ALL SELECT 'KN_DEMO_HOURS', 'KN_FEEDBACK_DEMO_01', TRUE, '工作日服务台的开放时段一眼就能找到。', 10
    UNION ALL SELECT 'KN_DEMO_HOURS', 'KN_FEEDBACK_DEMO_02', FALSE, '还想看到节假日安排的查询入口。', 24
    UNION ALL SELECT 'KN_DEMO_HOURS', 'KN_FEEDBACK_DEMO_03', TRUE, '看清了这是服务台时间，方便安排咨询。', 45
    UNION ALL SELECT 'KN_DEMO_HOURS', 'KN_FEEDBACK_DEMO_04', FALSE, '希望标清服务台和门诊挂号窗口的时间分别在哪里查。', 64
    UNION ALL SELECT 'KN_DEMO_LOCATION', 'KN_FEEDBACK_DEMO_01', TRUE, '从主入口到门诊大厅的方向比较明确。', 8
    UNION ALL SELECT 'KN_DEMO_LOCATION', 'KN_FEEDBACK_DEMO_02', TRUE, '知道到大厅后再看科室指引，少走了弯路。', 30
    UNION ALL SELECT 'KN_DEMO_LOCATION', 'KN_FEEDBACK_DEMO_03', FALSE, '从停车场过来时，希望也能看到路线。', 42
    UNION ALL SELECT 'KN_DEMO_LOCATION', 'KN_FEEDBACK_DEMO_04', FALSE, '想知道轮椅从哪个入口进入更方便。', 59
    UNION ALL SELECT 'KN_DEMO_REPORT', 'KN_FEEDBACK_DEMO_01', TRUE, '按说明在小程序的检查报告里找到了入口。', 11
    UNION ALL SELECT 'KN_DEMO_REPORT', 'KN_FEEDBACK_DEMO_02', TRUE, '线上查询和线下领取分得很清楚。', 29
    UNION ALL SELECT 'KN_DEMO_REPORT', 'KN_FEEDBACK_DEMO_03', FALSE, '希望补充代领纸质报告时要带的凭证。', 44
    UNION ALL SELECT 'KN_DEMO_REPORT', 'KN_FEEDBACK_DEMO_04', TRUE, '知道线下领取点可以先看检查回执。', 62
) AS sample
JOIN ai_triage_knowledge_articles AS article ON article.article_id = sample.article_id AND article.demo = TRUE
JOIN ai_triage_knowledge_versions AS version
  ON version.article_id = sample.article_id AND version.version_no = 1 AND version.status = 'PUBLISHED'
WHERE NOT EXISTS (
    SELECT 1 FROM ai_triage_knowledge_feedback AS existing
    WHERE existing.article_id = sample.article_id
      AND existing.version_no = version.version_no
      AND existing.patient_id = sample.patient_id
);
