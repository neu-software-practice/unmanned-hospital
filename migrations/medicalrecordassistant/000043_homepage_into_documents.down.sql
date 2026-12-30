CREATE TABLE IF NOT EXISTS case_homepages (
    encounter_no VARCHAR(64) PRIMARY KEY,
    version INT NOT NULL DEFAULT 1,
    status VARCHAR(32) NOT NULL,
    fields_json JSON NOT NULL,
    field_states_json JSON NOT NULL,
    field_updated_at_json JSON NOT NULL,
    diagnoses_json JSON NOT NULL,
    primary_diagnosis VARCHAR(1000) NOT NULL DEFAULT '',
    confirmed_by VARCHAR(64) NOT NULL DEFAULT '',
    confirmed_at_ms BIGINT NOT NULL DEFAULT 0,
    generated_at_ms BIGINT NOT NULL,
    updated_at_ms BIGINT NOT NULL,
    request_id VARCHAR(128) NOT NULL,
    UNIQUE KEY uk_homepage_request (request_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS homepage_revisions (
    revision_id VARCHAR(64) PRIMARY KEY,
    encounter_no VARCHAR(64) NOT NULL,
    version INT NOT NULL,
    actor_id VARCHAR(64) NOT NULL,
    reason VARCHAR(500) NOT NULL,
    before_json JSON NOT NULL,
    after_json JSON NOT NULL,
    request_id VARCHAR(128) NOT NULL,
    created_at_ms BIGINT NOT NULL,
    UNIQUE KEY uk_homepage_revision_request (request_id),
    INDEX idx_homepage_revisions (encounter_no, version DESC)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

INSERT IGNORE INTO homepage_revisions
 (revision_id,encounter_no,version,actor_id,reason,before_json,after_json,request_id,created_at_ms)
SELECT
 JSON_UNQUOTE(JSON_EXTRACT(a.details_json,'$.revision_id')),
 a.resource_id,
 JSON_EXTRACT(a.details_json,'$.version'),
 a.actor_id,
 JSON_UNQUOTE(JSON_EXTRACT(a.details_json,'$.reason')),
 JSON_EXTRACT(a.details_json,'$.before_json'),
 JSON_EXTRACT(a.details_json,'$.after_json'),
 a.request_id,
 a.created_at_ms
FROM audit_events a
WHERE a.action='HOMEPAGE_REVISION_IMPORT';

INSERT IGNORE INTO case_homepages
 (encounter_no,version,status,fields_json,field_states_json,field_updated_at_json,
  diagnoses_json,primary_diagnosis,confirmed_by,confirmed_at_ms,generated_at_ms,
  updated_at_ms,request_id)
SELECT d.encounter_no,d.current_version,
       JSON_UNQUOTE(JSON_EXTRACT(v.narrative,'$.status')),
       JSON_EXTRACT(v.narrative,'$.fields'),
       JSON_EXTRACT(v.narrative,'$.field_states'),
       JSON_EXTRACT(v.narrative,'$.field_updated_at_ms'),
       JSON_EXTRACT(v.narrative,'$.diagnoses'),
       JSON_UNQUOTE(JSON_EXTRACT(v.narrative,'$.primary_diagnosis')),
       JSON_UNQUOTE(JSON_EXTRACT(v.narrative,'$.confirmed_by')),
       JSON_EXTRACT(v.narrative,'$.confirmed_at_ms'),
       JSON_EXTRACT(v.narrative,'$.generated_at_ms'),
       d.updated_at_ms,
       d.request_id
FROM inpatient_documents d
JOIN document_versions v ON v.document_id=d.document_id AND v.version_no=d.current_version
WHERE d.doc_type='HOMEPAGE';

INSERT IGNORE INTO homepage_revisions
 (revision_id,encounter_no,version,actor_id,reason,before_json,after_json,request_id,created_at_ms)
SELECT CONCAT('HPR_MIG_',LEFT(v.version_id,54)),d.encounter_no,v.version_no,v.author_id,
       CASE WHEN v.reason='' THEN '迁移首页版本文书' ELSE v.reason END,
       '{}',JSON_EXTRACT(v.narrative,'$'),
       CONCAT('HOMEPAGE_REV_MIGRATION:',LEFT(v.version_id,100)),v.created_at_ms
FROM inpatient_documents d
JOIN document_versions v ON v.document_id=d.document_id
WHERE d.doc_type='HOMEPAGE';

DELETE r
FROM homepage_revisions r
WHERE r.revision_id LIKE 'HPR_MIG_%'
  AND EXISTS (
      SELECT 1
      FROM audit_events a
      WHERE a.action='HOMEPAGE_REVISION_IMPORT'
        AND a.resource_id=r.encounter_no
        AND JSON_UNQUOTE(JSON_EXTRACT(a.details_json,'$.version'))=CAST(r.version AS CHAR)
  );

DELETE FROM audit_events WHERE action='HOMEPAGE_REVISION_IMPORT';

DELETE s FROM document_signatures s
JOIN inpatient_documents d ON d.document_id=s.document_id
WHERE d.doc_type='HOMEPAGE';
DELETE v FROM document_versions v
JOIN inpatient_documents d ON d.document_id=v.document_id
WHERE d.doc_type='HOMEPAGE';
DELETE FROM inpatient_documents WHERE doc_type='HOMEPAGE';
