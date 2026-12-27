-- Demo package photographed for the medication assistant. Product identity is confirmed separately from dosing.
INSERT INTO ai_triage_medicine_articles (medicine_id, latest_version, published_version, demo)
SELECT 'MED_DEMO_IBUPROFEN_FANGMING', 1, 1, TRUE
WHERE NOT EXISTS (SELECT 1 FROM ai_triage_medicine_articles WHERE medicine_id = 'MED_DEMO_IBUPROFEN_FANGMING');

INSERT INTO ai_triage_medicine_versions
    (medicine_id, version_no, status, generic_name, brand_names, aliases, ingredient, strength, dosage_form,
     route, common_uses, directions, source_title, source_url, source_note, updated_at_ms, updated_by, reviewed_by)
SELECT 'MED_DEMO_IBUPROFEN_FANGMING', 1, 'PUBLISHED', '布洛芬片', '东方明',
       CONCAT('Ibuprofen Tablets', CHAR(10), '国药准字H37022628', CHAR(10), '山东方明药业集团股份有限公司'),
       '布洛芬', '0.1 克/片', '片剂', '口服',
       '用于缓解轻至中度疼痛，如头痛、牙痛和关节痛，也可用于普通感冒或流行性感冒引起的发热。',
       '口服。当前资料尚未核对具体用量、服用间隔、餐前餐后和儿童用量。请查阅本盒随附的说明书或咨询药师。',
       '东方医药网 · 山东方明布洛芬片（H37022628）', 'https://www.yaozs.com/z143543/',
       '名称、厂家、批准文号与包装照片核对，规格另见 39 药品通（https://ypk.39.net/712313/manual）。公开转载的用量信息有出入，待核对原说明书。',
       1797609600000, 'demo-package-label', NULL
WHERE EXISTS (SELECT 1 FROM ai_triage_medicine_articles
              WHERE medicine_id = 'MED_DEMO_IBUPROFEN_FANGMING' AND demo = TRUE
                AND latest_version = 1 AND published_version = 1)
  AND NOT EXISTS (SELECT 1 FROM ai_triage_medicine_versions
                  WHERE medicine_id = 'MED_DEMO_IBUPROFEN_FANGMING' AND version_no = 1);

-- Enrich only the original demo version. A draft or new publication from an administrator takes precedence.
UPDATE ai_triage_medicine_versions AS version
JOIN ai_triage_medicine_articles AS article ON article.medicine_id = version.medicine_id
SET version.common_uses = CONCAT_WS(CHAR(10),
       '缓解轻至中度头痛', '缓解轻至中度关节痛', '缓解轻至中度偏头痛', '缓解轻至中度牙痛',
       '缓解轻至中度肌肉痛', '缓解轻至中度神经痛', '缓解轻至中度痛经', '用于普通感冒或流行性感冒引起的发热'),
    version.directions = '口服，用于短期对症缓解。用于止痛不超过 5 天、退热不超过 3 天，症状未缓解请咨询医生。具体每次剂量、每日上限和饭前饭后安排请核对本盒原说明书或咨询药师。',
    version.pediatric_guidance = '仅凭 5 岁无法确认这款 0.1 克片剂是否适用。请带上药盒及说明书，并向医生或药师提供孩子的当前体重。同批准文号的公开资料对儿童用量记载不一致，具体剂量未核实，请勿自行换算成人剂量。',
    version.contraindications = '曾对布洛芬、阿司匹林或其他非甾体抗炎药发生过敏反应者禁用。',
    version.precautions = '服药期间避免饮酒。止痛超过 5 天或退热超过 3 天仍无缓解时，及时咨询医生。',
    version.storage = '密封保存，并放在儿童接触不到的地方。有效期以手中包装标注为准。',
    version.interaction_notes = '避免与其他非甾体抗炎药或成分重复的解热镇痛药自行合用。正在使用抗凝药时，合用前请咨询医生或药师。',
    version.source_note = '厂商、批准文号和规格与包装一致。对照东方医药网及 39 药品通同文号说明，仅采用相符的警示、短期使用及储存信息。成人和儿童剂量记载有出入，待核对原说明书。'
WHERE version.medicine_id = 'MED_DEMO_IBUPROFEN_FANGMING' AND version.version_no = 1
  AND version.updated_by = 'demo-package-label' AND article.demo = TRUE
  AND article.latest_version = 1 AND article.published_version = 1;

INSERT INTO ai_triage_medicine_adverse_reactions (medicine_id, version_no, adverse_reactions)
SELECT version.medicine_id, version.version_no,
       '可能出现恶心、呕吐、烧心或消化不良，也可能出现皮疹。出现黑便、呕血或严重过敏反应时，应停用并立即就医。'
FROM ai_triage_medicine_versions AS version
JOIN ai_triage_medicine_articles AS article ON article.medicine_id = version.medicine_id
WHERE version.medicine_id = 'MED_DEMO_IBUPROFEN_FANGMING' AND version.version_no = 1
  AND version.updated_by = 'demo-package-label' AND article.demo = TRUE
  AND article.latest_version = 1 AND article.published_version = 1
  AND NOT EXISTS (SELECT 1 FROM ai_triage_medicine_adverse_reactions AS adverse
                  WHERE adverse.medicine_id = version.medicine_id AND adverse.version_no = version.version_no);

-- Demo entries based on the named US product labels. Version 2 replaces the original placeholders.
INSERT INTO ai_triage_medicine_articles (medicine_id, latest_version, published_version, demo)
SELECT 'MED_DEMO_PARACETAMOL', 2, NULL, TRUE
WHERE NOT EXISTS (SELECT 1 FROM ai_triage_medicine_articles WHERE medicine_id = 'MED_DEMO_PARACETAMOL');
INSERT INTO ai_triage_medicine_articles (medicine_id, latest_version, published_version, demo)
SELECT 'MED_DEMO_LORATADINE', 2, NULL, TRUE
WHERE NOT EXISTS (SELECT 1 FROM ai_triage_medicine_articles WHERE medicine_id = 'MED_DEMO_LORATADINE');
INSERT INTO ai_triage_medicine_articles (medicine_id, latest_version, published_version, demo)
SELECT 'MED_DEMO_IBUPROFEN', 2, NULL, TRUE
WHERE NOT EXISTS (SELECT 1 FROM ai_triage_medicine_articles WHERE medicine_id = 'MED_DEMO_IBUPROFEN');
INSERT INTO ai_triage_medicine_articles (medicine_id, latest_version, published_version, demo)
SELECT 'MED_DEMO_AMOXICILLIN', 2, NULL, TRUE
WHERE NOT EXISTS (SELECT 1 FROM ai_triage_medicine_articles WHERE medicine_id = 'MED_DEMO_AMOXICILLIN');
INSERT INTO ai_triage_medicine_articles (medicine_id, latest_version, published_version, demo)
SELECT 'MED_DEMO_MONTELUKAST', 2, NULL, TRUE
WHERE NOT EXISTS (SELECT 1 FROM ai_triage_medicine_articles WHERE medicine_id = 'MED_DEMO_MONTELUKAST');

INSERT INTO ai_triage_medicine_versions
    (medicine_id, version_no, status, generic_name, brand_names, aliases, ingredient, strength, dosage_form,
     route, common_uses, directions, pediatric_guidance, contraindications, precautions, storage,
     interaction_notes, source_title, source_url, source_note, updated_at_ms, updated_by, reviewed_by)
SELECT 'MED_DEMO_PARACETAMOL', 2, 'PUBLISHED', '对乙酰氨基酚片', 'Tylenol Regular Strength', '扑热息痛', '对乙酰氨基酚',
       '325 mg/片', '片剂', '口服', '暂时退热，缓解头痛、牙痛、肌肉痛等轻度疼痛。',
       '美国版 Tylenol Regular Strength 325 mg 片说明书。成人及 12 岁以上（含 12 岁）：有症状时每 4 至 6 小时口服 2 片。除非医师另有指示，24 小时内最多 10 片，连续使用不超过 10 天。',
       '6 至 11 岁：有症状时每 4 至 6 小时口服 1 片，24 小时内最多 5 片，除非医师另有指示，连续使用不超过 5 天。6 岁以下先咨询医生。',
       '对本品成分过敏者禁用。不要与其他含对乙酰氨基酚的药品同服。',
       '有肝病者先咨询医生。过量可造成严重肝损伤。发热加重或持续超过 3 天，应停用并咨询医生。',
       '20 至 25 ℃ 保存，包装或封口破损时勿用。',
       '正在服用华法林者，用药前请咨询医生或药师。',
       'DailyMed · 美国版 Tylenol Regular Strength 325 mg', 'https://dailymed.nlm.nih.gov/dailymed/drugInfo.cfm?setid=1622f694-4d63-4c56-8737-fae31f0ecfb7',
       '课程演示，摘自该美国版产品标签。实际用药请核对手中药品的说明书。',
       1797609600000, 'demo-labels-v2', 'demo-admin'
WHERE EXISTS (SELECT 1 FROM ai_triage_medicine_articles
              WHERE medicine_id = 'MED_DEMO_PARACETAMOL' AND demo = TRUE
                AND ((latest_version = 1 AND published_version = 1)
                     OR (latest_version = 2 AND published_version IS NULL)))
  AND NOT EXISTS (SELECT 1 FROM ai_triage_medicine_versions WHERE medicine_id = 'MED_DEMO_PARACETAMOL' AND version_no = 2);

INSERT INTO ai_triage_medicine_versions
    (medicine_id, version_no, status, generic_name, brand_names, aliases, ingredient, strength, dosage_form,
     route, common_uses, directions, pediatric_guidance, contraindications, precautions, storage,
     interaction_notes, source_title, source_url, source_note, updated_at_ms, updated_by, reviewed_by)
SELECT 'MED_DEMO_LORATADINE', 2, 'PUBLISHED', '氯雷他定片', 'Claritin', '抗过敏片', '氯雷他定',
       '10 mg/片', '片剂', '口服', '暂时缓解花粉症或其他上呼吸道过敏引起的流鼻涕、打喷嚏、眼痒流泪等症状。',
       '美国版 Claritin 10 mg 片说明书。成人及 6 岁以上（含 6 岁）：每日口服 1 片，24 小时内最多 1 片。患有肝病或肾病者，用药前先咨询医生。',
       '本条目为 10 mg 片剂。6 岁以下儿童用药前先咨询医生。',
       '曾对本品或其成分出现过敏反应者禁用。',
       '超过说明书剂量可能引起嗜睡。有肝病或肾病者，剂量由医生判断。',
       '20 至 25 ℃ 保存，泡罩装需防过度潮湿。',
       NULL,
       'DailyMed · 美国版 Claritin 10 mg', 'https://dailymed.nlm.nih.gov/dailymed/drugInfo.cfm?setid=660ac9df-f1b1-4c89-94dd-9fae0a013f3c',
       '课程演示，摘自该美国版产品标签。实际用药请核对手中药品的说明书。',
       1797609600000, 'demo-labels-v2', 'demo-admin'
WHERE EXISTS (SELECT 1 FROM ai_triage_medicine_articles
              WHERE medicine_id = 'MED_DEMO_LORATADINE' AND demo = TRUE
                AND ((latest_version = 1 AND published_version = 1)
                     OR (latest_version = 2 AND published_version IS NULL)))
  AND NOT EXISTS (SELECT 1 FROM ai_triage_medicine_versions WHERE medicine_id = 'MED_DEMO_LORATADINE' AND version_no = 2);

INSERT INTO ai_triage_medicine_versions
    (medicine_id, version_no, status, generic_name, brand_names, aliases, ingredient, strength, dosage_form,
     route, common_uses, directions, pediatric_guidance, contraindications, precautions, storage,
     interaction_notes, source_title, source_url, source_note, updated_at_ms, updated_by, reviewed_by)
SELECT 'MED_DEMO_IBUPROFEN', 2, 'PUBLISHED', '布洛芬片', 'Advil', CONCAT('解热镇痛药', CHAR(10), 'Ibuprofen Tablets'), '布洛芬',
       '200 mg/片', '包衣片', '口服', '暂时退热，缓解头痛、牙痛、肌肉痛和痛经等轻度疼痛。',
       '美国版 Advil 200 mg 包衣片说明书。成人及 12 岁以上（含 12 岁）：有症状时每 4 至 6 小时口服 1 片。1 片效果不足时可用 2 片。使用最低有效剂量，除非医师另有指示，24 小时内最多 6 片。胃部不适时可随食物或牛奶服用。',
       '12 岁以下儿童用药前先咨询医生。',
       '曾对止痛或退热药发生过敏反应者勿用。心脏手术前后紧邻时段勿用。',
       '本品有胃肠道出血风险。有胃病、肾病、心脏病、高血压、哮喘或中风病史者，用前先咨询医生。怀孕 20 周及以后，除非医生明确指导，勿用。',
       '20 至 25 ℃ 保存，避免高于 40 ℃ 的高温。',
       '正在用阿司匹林预防心脏病发作或中风，或正在服其他药物者，用药前请咨询医生或药师。',
       'DailyMed · 美国版 Advil 200 mg 包衣片', 'https://dailymed.nlm.nih.gov/dailymed/drugInfo.cfm?setid=1a665e64-9f30-be37-4a83-38789f1f1e89',
       '课程演示，摘自该美国版产品标签。实际用药请核对手中药品的说明书。',
       1797609600000, 'demo-labels-v2', 'demo-admin'
WHERE EXISTS (SELECT 1 FROM ai_triage_medicine_articles
              WHERE medicine_id = 'MED_DEMO_IBUPROFEN' AND demo = TRUE
                AND ((latest_version = 1 AND published_version = 1)
                     OR (latest_version = 2 AND published_version IS NULL)))
  AND NOT EXISTS (SELECT 1 FROM ai_triage_medicine_versions WHERE medicine_id = 'MED_DEMO_IBUPROFEN' AND version_no = 2);

INSERT INTO ai_triage_medicine_versions
    (medicine_id, version_no, status, generic_name, brand_names, aliases, ingredient, strength, dosage_form,
     route, common_uses, directions, pediatric_guidance, contraindications, precautions, storage,
     interaction_notes, source_title, source_url, source_note, updated_at_ms, updated_by, reviewed_by)
SELECT 'MED_DEMO_AMOXICILLIN', 2, 'PUBLISHED', '阿莫西林胶囊', 'Sandoz', '阿莫西林', '阿莫西林',
       '500 mg/粒', '胶囊', '口服', '用于医师诊断的部分敏感细菌感染，具体适应证见说明书。',
       '美国版 Sandoz 500 mg 胶囊说明书。按处方口服，建议在开始进餐时服用，以减少胃肠不适。每次用量、间隔和疗程由医生结合感染部位、严重程度、年龄、体重与肾功能决定。',
       '儿童用量需由医生按体重、年龄和感染情况确定。请按处方核对剂型和规格。',
       '对阿莫西林或其他 β-内酰胺类抗菌药有严重过敏史者禁用。',
       '用药期间如发生严重过敏反应，应立即就医。处方疗程由医生决定。',
       '20 至 25 ℃ 保存，使用密闭、避光容器。',
       NULL,
       'DailyMed · 美国版 Sandoz 阿莫西林胶囊', 'https://dailymed.nlm.nih.gov/dailymed/drugInfo.cfm?setid=13bd4214-9b7f-425b-af5f-fc1ddc678230',
       '课程演示，摘自该美国版产品说明书。本条目展示 500 mg 胶囊。',
       1797609600000, 'demo-labels-v2', 'demo-admin'
WHERE EXISTS (SELECT 1 FROM ai_triage_medicine_articles
              WHERE medicine_id = 'MED_DEMO_AMOXICILLIN' AND demo = TRUE
                AND ((latest_version = 1 AND published_version = 1)
                     OR (latest_version = 2 AND published_version IS NULL)))
  AND NOT EXISTS (SELECT 1 FROM ai_triage_medicine_versions WHERE medicine_id = 'MED_DEMO_AMOXICILLIN' AND version_no = 2);

INSERT INTO ai_triage_medicine_versions
    (medicine_id, version_no, status, generic_name, brand_names, aliases, ingredient, strength, dosage_form,
     route, common_uses, directions, pediatric_guidance, contraindications, precautions, storage,
     interaction_notes, source_title, source_url, source_note, updated_at_ms, updated_by, reviewed_by)
SELECT 'MED_DEMO_MONTELUKAST', 2, 'PUBLISHED', '孟鲁司特钠片', 'Singulair', '孟鲁司特', '孟鲁司特钠',
       '10 mg/片', '薄膜衣片', '口服', '用于哮喘的预防和长期治疗。过敏性鼻炎患者仅在其他治疗效果不足或不耐受时由医生考虑使用。',
       '美国版 Singulair 10 mg 薄膜衣片说明书。15 岁以上（含 15 岁）遵处方用药。用于哮喘长期控制时，每晚口服 1 片，可随餐或空腹。用于过敏性鼻炎时，每日口服 1 片，服用时间可个体化，与进餐无关。合并哮喘和过敏性鼻炎时，每晚只服 1 次。',
       '本条目为 10 mg 薄膜衣片，适用于 15 岁以上（含 15 岁）。较小儿童的剂型、适用条件和用量请按医嘱确定。',
       '对本品任何成分过敏者禁用。',
       '本品不能缓解急性哮喘发作。如出现新发睡眠、情绪或行为异常等神经精神症状，按说明书立即停药并联系医生。',
       '20 至 25 ℃ 保存，置于原包装内避光防潮。',
       NULL,
       'DailyMed · 美国版 Singulair 10 mg 薄膜衣片', 'https://dailymed.nlm.nih.gov/dailymed/drugInfo.cfm?setid=482dcc92-b47f-4ea6-854a-f5ac2aea7842',
       '课程演示，摘自该美国版产品说明书。此处展示哮喘长期控制和过敏性鼻炎两种用法。',
       1797609600000, 'demo-labels-v2', 'demo-admin'
WHERE EXISTS (SELECT 1 FROM ai_triage_medicine_articles
              WHERE medicine_id = 'MED_DEMO_MONTELUKAST' AND demo = TRUE
                AND ((latest_version = 1 AND published_version = 1)
                     OR (latest_version = 2 AND published_version IS NULL)))
  AND NOT EXISTS (SELECT 1 FROM ai_triage_medicine_versions WHERE medicine_id = 'MED_DEMO_MONTELUKAST' AND version_no = 2);

-- Add the exact English label to existing copies of the original Advil seed.
UPDATE ai_triage_medicine_versions
SET aliases = CONCAT('解热镇痛药', CHAR(10), 'Ibuprofen Tablets')
WHERE medicine_id = 'MED_DEMO_IBUPROFEN' AND version_no = 2 AND updated_by = 'demo-labels-v2'
  AND aliases = '解热镇痛药';

-- Advance fresh entries and untouched seed entries only. Keep administrator versions and drafts.
UPDATE ai_triage_medicine_articles a
SET latest_version = 2, published_version = 2
WHERE a.demo = TRUE
  AND EXISTS (SELECT 1 FROM ai_triage_medicine_versions v
              WHERE v.medicine_id = a.medicine_id AND v.version_no = 2 AND v.updated_by = 'demo-labels-v2')
  AND ((a.latest_version = 2 AND a.published_version IS NULL)
       OR (a.latest_version = 1 AND a.published_version = 1
           AND EXISTS (SELECT 1 FROM ai_triage_medicine_versions v
                       WHERE v.medicine_id = a.medicine_id AND v.version_no = 1 AND v.updated_by = 'demo-editor')));

INSERT INTO ai_triage_medicine_interactions
    (medicine_id, related_medicine_id, interaction_level, description, source_title, updated_at_ms)
SELECT 'MED_DEMO_PARACETAMOL', 'MED_DEMO_LORATADINE', 'UNKNOWN',
       '演示资料未确认这两种药的合用关系，不能据此判断可以同时使用，请咨询医生或药师。',
       '演示药品相互作用登记表', 1797609600000
WHERE NOT EXISTS (SELECT 1 FROM ai_triage_medicine_interactions
                  WHERE medicine_id = 'MED_DEMO_PARACETAMOL' AND related_medicine_id = 'MED_DEMO_LORATADINE');
INSERT INTO ai_triage_medicine_interactions
    (medicine_id, related_medicine_id, interaction_level, description, source_title, updated_at_ms)
SELECT 'MED_DEMO_LORATADINE', 'MED_DEMO_PARACETAMOL', 'UNKNOWN',
       '演示资料未确认这两种药的合用关系，不能据此判断可以同时使用，请咨询医生或药师。',
       '演示药品相互作用登记表', 1797609600000
WHERE NOT EXISTS (SELECT 1 FROM ai_triage_medicine_interactions
                  WHERE medicine_id = 'MED_DEMO_LORATADINE' AND related_medicine_id = 'MED_DEMO_PARACETAMOL');
