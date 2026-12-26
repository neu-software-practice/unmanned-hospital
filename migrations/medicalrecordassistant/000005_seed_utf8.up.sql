-- Repair only the built-in Chinese seed values inserted by migrations 000002,
-- 000003, and 000004 when the MySQL client treated UTF-8 input as latin1.
-- Each update requires both the seed primary key and the exact double-encoded
-- bytes, so correct values, customized rows, and non-seed rows are untouched.

-- document_templates seeded by 000002_documents_ai.up.sql.
UPDATE document_templates
SET name = '入院记录模板'
WHERE template_id = 'TPL_ADMISSION_RECORD_V1'
  AND request_id = 'SEED_TEMPLATE_ADMISSION_V1'
  AND HEX(name) = HEX(CONVERT(CONVERT(CAST('入院记录模板' AS BINARY) USING latin1) USING utf8mb4));

UPDATE document_templates
SET name = '首次病程模板'
WHERE template_id = 'TPL_FIRST_PROGRESS_NOTE_V1'
  AND request_id = 'SEED_TEMPLATE_PROGRESS_V1'
  AND HEX(name) = HEX(CONVERT(CONVERT(CAST('首次病程模板' AS BINARY) USING latin1) USING utf8mb4));

-- document_templates seeded by 000003_quality_standards_archive.up.sql.
UPDATE document_templates
SET name = '出院小结模板'
WHERE template_id = 'TPL_DISCHARGE_SUMMARY_V1'
  AND request_id = 'SEED_TEMPLATE_DISCHARGE_V1'
  AND HEX(name) = HEX(CONVERT(CONVERT(CAST('出院小结模板' AS BINARY) USING latin1) USING utf8mb4));

UPDATE document_templates
SET name = '护理记录模板'
WHERE template_id = 'TPL_NURSING_RECORD_V1'
  AND request_id = 'SEED_TEMPLATE_NURSING_V1'
  AND HEX(name) = HEX(CONVERT(CONVERT(CAST('护理记录模板' AS BINARY) USING latin1) USING utf8mb4));

-- document_templates seeded by 000004_launch_hardening.up.sql.
UPDATE document_templates
SET name = '日常病程模板'
WHERE template_id = 'TPL_DAILY_PROGRESS_V1'
  AND request_id = 'SEED_TEMPLATE_DAILY_V1'
  AND HEX(name) = HEX(CONVERT(CONVERT(CAST('日常病程模板' AS BINARY) USING latin1) USING utf8mb4));

UPDATE document_templates
SET name = '交接班记录模板'
WHERE template_id = 'TPL_HANDOVER_V1'
  AND request_id = 'SEED_TEMPLATE_HANDOVER_V1'
  AND HEX(name) = HEX(CONVERT(CONVERT(CAST('交接班记录模板' AS BINARY) USING latin1) USING utf8mb4));

UPDATE document_templates
SET name = '抢救记录模板'
WHERE template_id = 'TPL_RESCUE_V1'
  AND request_id = 'SEED_TEMPLATE_RESCUE_V1'
  AND HEX(name) = HEX(CONVERT(CONVERT(CAST('抢救记录模板' AS BINARY) USING latin1) USING utf8mb4));

-- quality_rules seeded by 000003_quality_standards_archive.up.sql.
UPDATE quality_rules
SET title = '文书必填段落'
WHERE rule_id = 'QR_REQUIRED_SECTIONS_V1'
  AND rule_code = 'REQUIRED_SECTIONS'
  AND version = 1
  AND standard_profile = 'DEMO_CASE_V1'
  AND HEX(title) = HEX(CONVERT(CONVERT(CAST('文书必填段落' AS BINARY) USING latin1) USING utf8mb4));

UPDATE quality_rules
SET description = '模板要求的全部段落必须有内容。'
WHERE rule_id = 'QR_REQUIRED_SECTIONS_V1'
  AND rule_code = 'REQUIRED_SECTIONS'
  AND version = 1
  AND standard_profile = 'DEMO_CASE_V1'
  AND HEX(description) = HEX(CONVERT(CONVERT(CAST('模板要求的全部段落必须有内容。' AS BINARY) USING latin1) USING utf8mb4));

UPDATE quality_rules
SET title = '文书必填字段'
WHERE rule_id = 'QR_REQUIRED_FIELDS_V1'
  AND rule_code = 'REQUIRED_FIELDS'
  AND version = 1
  AND standard_profile = 'DEMO_CASE_V1'
  AND HEX(title) = HEX(CONVERT(CONVERT(CAST('文书必填字段' AS BINARY) USING latin1) USING utf8mb4));

UPDATE quality_rules
SET description = '关键临床字段必须有明确内容。'
WHERE rule_id = 'QR_REQUIRED_FIELDS_V1'
  AND rule_code = 'REQUIRED_FIELDS'
  AND version = 1
  AND standard_profile = 'DEMO_CASE_V1'
  AND HEX(description) = HEX(CONVERT(CONVERT(CAST('关键临床字段必须有明确内容。' AS BINARY) USING latin1) USING utf8mb4));

UPDATE quality_rules
SET title = '出院必需文书'
WHERE rule_id = 'QR_REQUIRED_DOCUMENTS_V1'
  AND rule_code = 'REQUIRED_DOCUMENTS'
  AND version = 1
  AND standard_profile = 'DEMO_CASE_V1'
  AND HEX(title) = HEX(CONVERT(CONVERT(CAST('出院必需文书' AS BINARY) USING latin1) USING utf8mb4));

UPDATE quality_rules
SET description = '出院归档前必须存在入院记录、首次病程和出院小结。'
WHERE rule_id = 'QR_REQUIRED_DOCUMENTS_V1'
  AND rule_code = 'REQUIRED_DOCUMENTS'
  AND version = 1
  AND standard_profile = 'DEMO_CASE_V1'
  AND HEX(description) = HEX(CONVERT(CONVERT(CAST('出院归档前必须存在入院记录、首次病程和出院小结。' AS BINARY) USING latin1) USING utf8mb4));

UPDATE quality_rules
SET title = '文书书写时限'
WHERE rule_id = 'QR_DOCUMENT_DEADLINE_V1'
  AND rule_code = 'DOCUMENT_DEADLINE'
  AND version = 1
  AND standard_profile = 'DEMO_CASE_V1'
  AND HEX(title) = HEX(CONVERT(CONVERT(CAST('文书书写时限' AS BINARY) USING latin1) USING utf8mb4));

UPDATE quality_rules
SET description = '未按服务器时限完成入院记录或首次病程。'
WHERE rule_id = 'QR_DOCUMENT_DEADLINE_V1'
  AND rule_code = 'DOCUMENT_DEADLINE'
  AND version = 1
  AND standard_profile = 'DEMO_CASE_V1'
  AND HEX(description) = HEX(CONVERT(CONVERT(CAST('未按服务器时限完成入院记录或首次病程。' AS BINARY) USING latin1) USING utf8mb4));

UPDATE quality_rules
SET title = '必需文书签署'
WHERE rule_id = 'QR_DOCUMENT_SIGNED_V1'
  AND rule_code = 'DOCUMENT_SIGNED'
  AND version = 1
  AND standard_profile = 'DEMO_CASE_V1'
  AND HEX(title) = HEX(CONVERT(CONVERT(CAST('必需文书签署' AS BINARY) USING latin1) USING utf8mb4));

UPDATE quality_rules
SET description = '出院前必需文书必须由医生完成签署。'
WHERE rule_id = 'QR_DOCUMENT_SIGNED_V1'
  AND rule_code = 'DOCUMENT_SIGNED'
  AND version = 1
  AND standard_profile = 'DEMO_CASE_V1'
  AND HEX(description) = HEX(CONVERT(CONVERT(CAST('出院前必需文书必须由医生完成签署。' AS BINARY) USING latin1) USING utf8mb4));

UPDATE quality_rules
SET title = '病案首页确认'
WHERE rule_id = 'QR_HOMEPAGE_CONFIRMED_V1'
  AND rule_code = 'HOMEPAGE_CONFIRMED'
  AND version = 1
  AND standard_profile = 'DEMO_CASE_V1'
  AND HEX(title) = HEX(CONVERT(CONVERT(CAST('病案首页确认' AS BINARY) USING latin1) USING utf8mb4));

UPDATE quality_rules
SET description = '归档前病案首页必须经医生确认主要诊断和出院诊断。'
WHERE rule_id = 'QR_HOMEPAGE_CONFIRMED_V1'
  AND rule_code = 'HOMEPAGE_CONFIRMED'
  AND version = 1
  AND standard_profile = 'DEMO_CASE_V1'
  AND HEX(description) = HEX(CONVERT(CONVERT(CAST('归档前病案首页必须经医生确认主要诊断和出院诊断。' AS BINARY) USING latin1) USING utf8mb4));

UPDATE quality_rules
SET title = '出院时间逻辑'
WHERE rule_id = 'QR_DISCHARGE_DATE_ORDER_V1'
  AND rule_code = 'DISCHARGE_DATE_ORDER'
  AND version = 1
  AND standard_profile = 'DEMO_CASE_V1'
  AND HEX(title) = HEX(CONVERT(CONVERT(CAST('出院时间逻辑' AS BINARY) USING latin1) USING utf8mb4));

UPDATE quality_rules
SET description = '出院时间不得早于入院时间。'
WHERE rule_id = 'QR_DISCHARGE_DATE_ORDER_V1'
  AND rule_code = 'DISCHARGE_DATE_ORDER'
  AND version = 1
  AND standard_profile = 'DEMO_CASE_V1'
  AND HEX(description) = HEX(CONVERT(CONVERT(CAST('出院时间不得早于入院时间。' AS BINARY) USING latin1) USING utf8mb4));

-- standard_packages seeded by 000003_quality_standards_archive.up.sql.
UPDATE standard_packages
SET name = '演示用 ICD-10 精简词表'
WHERE package_id = 'PKG_DEMO_ICD10_V1'
  AND request_id = 'SEED_STANDARD_ICD_V1'
  AND HEX(name) = HEX(CONVERT(CONVERT(CAST('演示用 ICD-10 精简词表' AS BINARY) USING latin1) USING utf8mb4));

UPDATE standard_packages
SET name = '演示用最小质控规则包'
WHERE package_id = 'PKG_DEMO_QUALITY_RULES_V1'
  AND request_id = 'SEED_STANDARD_QC_V1'
  AND HEX(name) = HEX(CONVERT(CONVERT(CAST('演示用最小质控规则包' AS BINARY) USING latin1) USING utf8mb4));

-- JSON string values in the ICD package. JSON_REPLACE preserves all other
-- members and does not recreate a member that a user has removed.
UPDATE standard_packages
SET content_json = JSON_REPLACE(content_json, '$.notice', '演示数据，不可用于正式编码')
WHERE package_id = 'PKG_DEMO_ICD10_V1'
  AND request_id = 'SEED_STANDARD_ICD_V1'
  AND HEX(JSON_UNQUOTE(JSON_EXTRACT(content_json, '$.notice'))) =
      HEX(CONVERT(CONVERT(CAST('演示数据，不可用于正式编码' AS BINARY) USING latin1) USING utf8mb4));

UPDATE standard_packages
SET content_json = JSON_REPLACE(content_json, '$.items[0].term', '高血压')
WHERE package_id = 'PKG_DEMO_ICD10_V1'
  AND request_id = 'SEED_STANDARD_ICD_V1'
  AND HEX(JSON_UNQUOTE(JSON_EXTRACT(content_json, '$.items[0].term'))) =
      HEX(CONVERT(CONVERT(CAST('高血压' AS BINARY) USING latin1) USING utf8mb4));

UPDATE standard_packages
SET content_json = JSON_REPLACE(content_json, '$.items[0].synonyms[0]', '原发性高血压')
WHERE package_id = 'PKG_DEMO_ICD10_V1'
  AND request_id = 'SEED_STANDARD_ICD_V1'
  AND HEX(JSON_UNQUOTE(JSON_EXTRACT(content_json, '$.items[0].synonyms[0]'))) =
      HEX(CONVERT(CONVERT(CAST('原发性高血压' AS BINARY) USING latin1) USING utf8mb4));

UPDATE standard_packages
SET content_json = JSON_REPLACE(content_json, '$.items[1].term', '2型糖尿病')
WHERE package_id = 'PKG_DEMO_ICD10_V1'
  AND request_id = 'SEED_STANDARD_ICD_V1'
  AND HEX(JSON_UNQUOTE(JSON_EXTRACT(content_json, '$.items[1].term'))) =
      HEX(CONVERT(CONVERT(CAST('2型糖尿病' AS BINARY) USING latin1) USING utf8mb4));

UPDATE standard_packages
SET content_json = JSON_REPLACE(content_json, '$.items[1].synonyms[0]', 'II型糖尿病')
WHERE package_id = 'PKG_DEMO_ICD10_V1'
  AND request_id = 'SEED_STANDARD_ICD_V1'
  AND HEX(JSON_UNQUOTE(JSON_EXTRACT(content_json, '$.items[1].synonyms[0]'))) =
      HEX(CONVERT(CONVERT(CAST('II型糖尿病' AS BINARY) USING latin1) USING utf8mb4));

UPDATE standard_packages
SET content_json = JSON_REPLACE(content_json, '$.items[2].term', '肺炎')
WHERE package_id = 'PKG_DEMO_ICD10_V1'
  AND request_id = 'SEED_STANDARD_ICD_V1'
  AND HEX(JSON_UNQUOTE(JSON_EXTRACT(content_json, '$.items[2].term'))) =
      HEX(CONVERT(CONVERT(CAST('肺炎' AS BINARY) USING latin1) USING utf8mb4));

UPDATE standard_packages
SET content_json = JSON_REPLACE(content_json, '$.items[2].synonyms[0]', '肺部感染')
WHERE package_id = 'PKG_DEMO_ICD10_V1'
  AND request_id = 'SEED_STANDARD_ICD_V1'
  AND HEX(JSON_UNQUOTE(JSON_EXTRACT(content_json, '$.items[2].synonyms[0]'))) =
      HEX(CONVERT(CONVERT(CAST('肺部感染' AS BINARY) USING latin1) USING utf8mb4));

-- standard_catalog_items seeded by 000003_quality_standards_archive.up.sql.
UPDATE standard_catalog_items
SET term = '高血压'
WHERE package_id = 'PKG_DEMO_ICD10_V1'
  AND item_code = 'I10'
  AND HEX(term) = HEX(CONVERT(CONVERT(CAST('高血压' AS BINARY) USING latin1) USING utf8mb4));

UPDATE standard_catalog_items
SET synonyms_json = JSON_REPLACE(synonyms_json, '$[0]', '原发性高血压')
WHERE package_id = 'PKG_DEMO_ICD10_V1'
  AND item_code = 'I10'
  AND HEX(JSON_UNQUOTE(JSON_EXTRACT(synonyms_json, '$[0]'))) =
      HEX(CONVERT(CONVERT(CAST('原发性高血压' AS BINARY) USING latin1) USING utf8mb4));

UPDATE standard_catalog_items
SET term = '2型糖尿病'
WHERE package_id = 'PKG_DEMO_ICD10_V1'
  AND item_code = 'E11.9'
  AND HEX(term) = HEX(CONVERT(CONVERT(CAST('2型糖尿病' AS BINARY) USING latin1) USING utf8mb4));

UPDATE standard_catalog_items
SET synonyms_json = JSON_REPLACE(synonyms_json, '$[0]', 'II型糖尿病')
WHERE package_id = 'PKG_DEMO_ICD10_V1'
  AND item_code = 'E11.9'
  AND HEX(JSON_UNQUOTE(JSON_EXTRACT(synonyms_json, '$[0]'))) =
      HEX(CONVERT(CONVERT(CAST('II型糖尿病' AS BINARY) USING latin1) USING utf8mb4));

UPDATE standard_catalog_items
SET term = '肺炎'
WHERE package_id = 'PKG_DEMO_ICD10_V1'
  AND item_code = 'J18.9'
  AND HEX(term) = HEX(CONVERT(CONVERT(CAST('肺炎' AS BINARY) USING latin1) USING utf8mb4));

UPDATE standard_catalog_items
SET synonyms_json = JSON_REPLACE(synonyms_json, '$[0]', '肺部感染')
WHERE package_id = 'PKG_DEMO_ICD10_V1'
  AND item_code = 'J18.9'
  AND HEX(JSON_UNQUOTE(JSON_EXTRACT(synonyms_json, '$[0]'))) =
      HEX(CONVERT(CONVERT(CAST('肺部感染' AS BINARY) USING latin1) USING utf8mb4));
