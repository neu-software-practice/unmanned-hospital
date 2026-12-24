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
    '演示院区的门诊服务台开放时间为工作日 08:00—17:00。实际就诊请查询预约医院当日公告。',
    '演示院区', '演示院区服务时间表', '虚构的门诊服务台开放时段。节假日和实际开放时间以就诊医院发布的通知为准。', 1797609600000, 'demo-editor', 'DOC_DEMO_001'
WHERE NOT EXISTS (SELECT 1 FROM ai_triage_knowledge_versions WHERE article_id = 'KN_DEMO_HOURS' AND version_no = 1);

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
