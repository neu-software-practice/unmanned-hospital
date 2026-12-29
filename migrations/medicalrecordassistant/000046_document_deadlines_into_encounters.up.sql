SET @add_document_deadlines = (
    SELECT IF(
        COUNT(*) = 0,
        'ALTER TABLE inpatient_encounters ADD COLUMN document_deadlines_json JSON NULL',
        'SELECT 1'
    )
    FROM information_schema.COLUMNS
    WHERE TABLE_SCHEMA=DATABASE()
      AND TABLE_NAME='inpatient_encounters'
      AND COLUMN_NAME='document_deadlines_json'
);
PREPARE add_document_deadlines FROM @add_document_deadlines;
EXECUTE add_document_deadlines;
DEALLOCATE PREPARE add_document_deadlines;

SET @backfill_document_deadlines = (
    SELECT IF(
        COUNT(*) > 0,
        'UPDATE inpatient_encounters e JOIN (SELECT encounter_no,JSON_ARRAYAGG(JSON_OBJECT(''deadline_id'',deadline_id,''encounter_no'',encounter_no,''doc_type'',doc_type,''template_id'',template_id,''template_version'',template_version,''due_at_ms'',due_at_ms,''status'',status,''completed_at_ms'',completed_at_ms,''completed_document_id'',completed_document_id,''completed_version'',completed_version,''created_at_ms'',created_at_ms)) AS deadlines_json FROM document_deadlines GROUP BY encounter_no) deadlines ON deadlines.encounter_no=e.encounter_no SET e.document_deadlines_json=deadlines.deadlines_json WHERE e.document_deadlines_json IS NULL',
        'SELECT 1'
    )
    FROM information_schema.TABLES
    WHERE TABLE_SCHEMA=DATABASE()
      AND TABLE_NAME='document_deadlines'
);
PREPARE backfill_document_deadlines FROM @backfill_document_deadlines;
EXECUTE backfill_document_deadlines;
DEALLOCATE PREPARE backfill_document_deadlines;

DROP TABLE IF EXISTS document_deadlines;
