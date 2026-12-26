DROP TABLE IF EXISTS export_blobs;
DROP TABLE IF EXISTS export_tasks;
DROP TABLE IF EXISTS archive_search_index;
DROP TABLE IF EXISTS case_archives;
DROP TABLE IF EXISTS icd_mappings;
DROP TABLE IF EXISTS standard_catalog_items;
DROP TABLE IF EXISTS standard_packages;
DROP TABLE IF EXISTS homepage_revisions;
DROP TABLE IF EXISTS case_homepages;
DROP TABLE IF EXISTS quality_ai_tasks;
DROP TABLE IF EXISTS quality_defects;
DROP TABLE IF EXISTS quality_runs;
DROP TABLE IF EXISTS quality_rules;

UPDATE inpatient_documents
SET status='DRAFT'
WHERE status IN ('QC_BLOCKED', 'READY_TO_SUBMIT');
SET @drop_new_document_status_check = (
    SELECT IF(
        COUNT(*) > 0,
        'ALTER TABLE inpatient_documents DROP CHECK chk_inpatient_document_status',
        'SELECT 1'
    )
    FROM information_schema.TABLE_CONSTRAINTS
    WHERE CONSTRAINT_SCHEMA=DATABASE()
      AND TABLE_NAME='inpatient_documents'
      AND CONSTRAINT_NAME='chk_inpatient_document_status'
      AND CONSTRAINT_TYPE='CHECK'
);
PREPARE drop_new_document_status_check FROM @drop_new_document_status_check;
EXECUTE drop_new_document_status_check;
DEALLOCATE PREPARE drop_new_document_status_check;

SET @restore_old_document_status_check = (
    SELECT IF(
        COUNT(*) = 0,
        'ALTER TABLE inpatient_documents ADD CONSTRAINT inpatient_documents_chk_2 CHECK (status IN (''DRAFT'',''GENERATED'',''SUBMITTED'',''SIGNED'',''REVISED'',''ARCHIVED''))',
        'SELECT 1'
    )
    FROM information_schema.TABLE_CONSTRAINTS
    WHERE CONSTRAINT_SCHEMA=DATABASE()
      AND TABLE_NAME='inpatient_documents'
      AND CONSTRAINT_NAME='inpatient_documents_chk_2'
      AND CONSTRAINT_TYPE='CHECK'
);
PREPARE restore_old_document_status_check FROM @restore_old_document_status_check;
EXECUTE restore_old_document_status_check;
DEALLOCATE PREPARE restore_old_document_status_check;
