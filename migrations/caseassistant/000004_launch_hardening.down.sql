UPDATE inpatient_documents SET sequence_no=1 WHERE sequence_no>1;
ALTER TABLE inpatient_documents DROP INDEX uk_document_occurrence;
ALTER TABLE inpatient_documents ADD UNIQUE KEY uk_document_encounter_type (encounter_no, doc_type);
ALTER TABLE inpatient_documents DROP COLUMN occurred_at_ms, DROP COLUMN sequence_no;
ALTER TABLE case_archives DROP COLUMN archive_actor, DROP COLUMN requested_by;
ALTER TABLE document_templates DROP COLUMN bound_rule_codes_json, DROP COLUMN allowed_roles_json,
 DROP COLUMN ai_sections_json, DROP COLUMN data_sources_json, DROP COLUMN default_sections_json,
 DROP COLUMN disease_code, DROP COLUMN department_name;
ALTER TABLE export_tasks DROP COLUMN lease_expires_at_ms, DROP COLUMN max_attempts, DROP COLUMN attempts;
ALTER TABLE quality_ai_tasks DROP COLUMN max_attempts, DROP COLUMN lease_expires_at_ms;
ALTER TABLE document_generation_tasks DROP COLUMN max_attempts, DROP COLUMN lease_expires_at_ms;
ALTER TABLE quality_defects DROP COLUMN waiver_expires_at_ms;
ALTER TABLE inpatient_cases DROP COLUMN owner_doctor_id;
DROP TABLE IF EXISTS work_dead_letters;
DROP TABLE IF EXISTS icd_mapping_revisions;
DROP TABLE IF EXISTS case_past_visits;
DROP TABLE IF EXISTS doctor_patient_grants;
DROP TABLE IF EXISTS doctor_ward_assignments;
DELETE FROM document_templates WHERE template_id IN ('TPL_DAILY_PROGRESS_V1','TPL_HANDOVER_V1','TPL_RESCUE_V1');
