SET @add_pre_columns = (
    SELECT IF(
        COUNT(*) = 0,
        'ALTER TABLE inpatient_encounters ADD COLUMN pre_status VARCHAR(32) NULL, ADD COLUMN pre_admission_no VARCHAR(64) NULL, ADD COLUMN source VARCHAR(32) NOT NULL DEFAULT '''' , ADD COLUMN source_encounter_id VARCHAR(64) NULL, ADD COLUMN preferred_ward_id VARCHAR(64) NOT NULL DEFAULT '''', ADD COLUMN preferred_bed_id VARCHAR(64) NOT NULL DEFAULT '''', ADD COLUMN admission_reason VARCHAR(1000) NOT NULL DEFAULT '''', ADD COLUMN preliminary_diagnosis VARCHAR(1000) NOT NULL DEFAULT '''', ADD COLUMN expected_admitted_at_ms BIGINT NOT NULL DEFAULT 0, ADD COLUMN priority VARCHAR(16) NOT NULL DEFAULT ''NORMAL'', ADD COLUMN attention VARCHAR(1000) NOT NULL DEFAULT '''', ADD COLUMN cancellation_reason VARCHAR(500) NOT NULL DEFAULT '''', ADD COLUMN cancelled_at_ms BIGINT NOT NULL DEFAULT 0',
        'SELECT 1'
    )
    FROM information_schema.COLUMNS
    WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='inpatient_encounters'
      AND COLUMN_NAME='pre_status'
);
PREPARE add_pre_columns FROM @add_pre_columns;
EXECUTE add_pre_columns;
DEALLOCATE PREPARE add_pre_columns;

INSERT IGNORE INTO inpatient_encounters
 (encounter_no,case_no,patient_id,department,ward_id,bed_id,attending_doctor_id,
  responsible_nursing_resource,nursing_level,condition_level,chief_complaint,
  admission_diagnosis,status,admitted_at_ms,discharged_at_ms,recorded_at_ms,version,
  standard_id,demo,request_id,active_bed_slot,active_case_slot,created_at_ms,updated_at_ms,
  pre_status,pre_admission_no,source,source_encounter_id,preferred_ward_id,preferred_bed_id,
  admission_reason,preliminary_diagnosis,expected_admitted_at_ms,priority,attention,
  cancellation_reason,cancelled_at_ms)
SELECT p.pre_admission_no,p.case_no,p.patient_id,p.department,p.preferred_ward_id,
       COALESCE(r.bed_id,p.preferred_bed_id),'','','LEVEL_2','STABLE',
       p.admission_reason,p.preliminary_diagnosis,'PRE_ADMISSION',0,0,p.created_at_ms,
       p.version,'',p.demo,p.request_id,NULL,NULL,p.created_at_ms,p.updated_at_ms,
       p.status,p.pre_admission_no,p.source,p.source_encounter_id,p.preferred_ward_id,p.preferred_bed_id,
       p.admission_reason,p.preliminary_diagnosis,p.expected_admitted_at_ms,p.priority,
       p.attention,p.cancellation_reason,p.cancelled_at_ms
FROM pre_admissions p
LEFT JOIN bed_reservations r ON r.pre_admission_no=p.pre_admission_no
 AND r.active_pre_admission_slot=1
WHERE p.encounter_no='';

DROP TABLE IF EXISTS pre_admissions;
