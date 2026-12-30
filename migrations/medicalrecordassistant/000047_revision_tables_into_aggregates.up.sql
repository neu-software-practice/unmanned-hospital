SET @add_case_revisions = (
    SELECT IF(
        COUNT(*) = 0,
        'ALTER TABLE inpatient_cases ADD COLUMN revisions_json JSON NULL',
        'SELECT 1'
    )
    FROM information_schema.COLUMNS
    WHERE TABLE_SCHEMA=DATABASE()
      AND TABLE_NAME='inpatient_cases'
      AND COLUMN_NAME='revisions_json'
);
PREPARE add_case_revisions FROM @add_case_revisions;
EXECUTE add_case_revisions;
DEALLOCATE PREPARE add_case_revisions;

SET @backfill_case_revisions = (
    SELECT IF(
        COUNT(*) > 0,
        'UPDATE inpatient_cases c JOIN (SELECT case_no,JSON_ARRAYAGG(JSON_OBJECT(''revision_id'',revision_id,''version'',version,''source_type'',source_type,''actor_id'',actor_id,''reason'',reason,''changed_fields_json'',CAST(changed_fields_json AS CHAR),''before_json'',CAST(before_json AS CHAR),''after_json'',CAST(after_json AS CHAR),''request_id'',request_id,''created_at_ms'',created_at_ms)) AS revisions_json FROM case_revisions GROUP BY case_no) revisions ON revisions.case_no=c.case_no SET c.revisions_json=revisions.revisions_json WHERE c.revisions_json IS NULL',
        'SELECT 1'
    )
    FROM information_schema.TABLES
    WHERE TABLE_SCHEMA=DATABASE()
      AND TABLE_NAME='case_revisions'
);
PREPARE backfill_case_revisions FROM @backfill_case_revisions;
EXECUTE backfill_case_revisions;
DEALLOCATE PREPARE backfill_case_revisions;

DROP TABLE IF EXISTS case_revisions;

SET @add_icd_revisions = (
    SELECT IF(
        COUNT(*) = 0,
        'ALTER TABLE icd_mappings ADD COLUMN revisions_json JSON NULL',
        'SELECT 1'
    )
    FROM information_schema.COLUMNS
    WHERE TABLE_SCHEMA=DATABASE()
      AND TABLE_NAME='icd_mappings'
      AND COLUMN_NAME='revisions_json'
);
PREPARE add_icd_revisions FROM @add_icd_revisions;
EXECUTE add_icd_revisions;
DEALLOCATE PREPARE add_icd_revisions;

SET @backfill_icd_revisions = (
    SELECT IF(
        COUNT(*) > 0,
        'UPDATE icd_mappings m JOIN (SELECT mapping_id,JSON_ARRAYAGG(JSON_OBJECT(''revision_id'',revision_id,''before_code'',before_code,''after_code'',after_code,''before_catalog_version'',before_catalog_version,''after_catalog_version'',after_catalog_version,''before_status'',before_status,''after_status'',after_status,''actor_id'',actor_id,''reason'',reason,''request_id'',request_id,''created_at_ms'',created_at_ms)) AS revisions_json FROM icd_mapping_revisions GROUP BY mapping_id) revisions ON revisions.mapping_id=m.mapping_id SET m.revisions_json=revisions.revisions_json WHERE m.revisions_json IS NULL',
        'SELECT 1'
    )
    FROM information_schema.TABLES
    WHERE TABLE_SCHEMA=DATABASE()
      AND TABLE_NAME='icd_mapping_revisions'
);
PREPARE backfill_icd_revisions FROM @backfill_icd_revisions;
EXECUTE backfill_icd_revisions;
DEALLOCATE PREPARE backfill_icd_revisions;

DROP TABLE IF EXISTS icd_mapping_revisions;
