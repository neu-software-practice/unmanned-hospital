DROP TEMPORARY TABLE IF EXISTS migration_case_homepages;
CREATE TEMPORARY TABLE migration_case_homepages (
    encounter_no VARCHAR(64),
    version INT,
    status VARCHAR(32),
    fields_json JSON,
    field_states_json JSON,
    field_updated_at_json JSON,
    diagnoses_json JSON,
    primary_diagnosis VARCHAR(1000),
    confirmed_by VARCHAR(64),
    confirmed_at_ms BIGINT,
    generated_at_ms BIGINT,
    updated_at_ms BIGINT,
    request_id VARCHAR(128)
);

SET @capture_case_homepages = (
    SELECT IF(
        COUNT(*) > 0,
        'INSERT INTO migration_case_homepages SELECT encounter_no,version,status,fields_json,field_states_json,field_updated_at_json,diagnoses_json,primary_diagnosis,confirmed_by,confirmed_at_ms,generated_at_ms,updated_at_ms,request_id FROM case_homepages',
        'SELECT 1'
    )
    FROM information_schema.TABLES
    WHERE TABLE_SCHEMA=DATABASE()
      AND TABLE_NAME='case_homepages'
);
PREPARE capture_case_homepages FROM @capture_case_homepages;
EXECUTE capture_case_homepages;
DEALLOCATE PREPARE capture_case_homepages;

DROP TEMPORARY TABLE IF EXISTS migration_homepage_revisions;
CREATE TEMPORARY TABLE migration_homepage_revisions (
    revision_id VARCHAR(64),
    encounter_no VARCHAR(64),
    version INT,
    actor_id VARCHAR(64),
    reason VARCHAR(500),
    before_json JSON,
    after_json JSON,
    request_id VARCHAR(128),
    created_at_ms BIGINT
);

SET @capture_homepage_revisions = (
    SELECT IF(
        COUNT(*) > 0,
        'INSERT INTO migration_homepage_revisions SELECT revision_id,encounter_no,version,actor_id,reason,before_json,after_json,request_id,created_at_ms FROM homepage_revisions',
        'SELECT 1'
    )
    FROM information_schema.TABLES
    WHERE TABLE_SCHEMA=DATABASE()
      AND TABLE_NAME='homepage_revisions'
);
PREPARE capture_homepage_revisions FROM @capture_homepage_revisions;
EXECUTE capture_homepage_revisions;
DEALLOCATE PREPARE capture_homepage_revisions;

INSERT IGNORE INTO inpatient_documents
 (document_id,encounter_no,case_no,patient_id,doc_type,title,template_id,template_version,
  current_version,status,created_by,request_id,created_at_ms,updated_at_ms)
SELECT CONCAT('HOME_',h.encounter_no),h.encounter_no,e.case_no,e.patient_id,'HOMEPAGE',
       '病案首页','',0,h.version,
       CASE WHEN h.status='CONFIRMED' THEN 'SIGNED' ELSE 'DRAFT' END,
       COALESCE(NULLIF(h.confirmed_by,''),'HOMEPAGE_MIGRATION'),
       CONCAT('HOMEPAGE_MIGRATION:',LEFT(h.encounter_no,100)),
       h.generated_at_ms,h.updated_at_ms
FROM migration_case_homepages h
JOIN inpatient_encounters e ON e.encounter_no=h.encounter_no;

INSERT IGNORE INTO document_versions
 (version_id,document_id,version_no,sections_json,narrative,source_type,author_id,
  reason,citations_json,created_at_ms)
SELECT CONCAT('HOME_',h.encounter_no,'_V',h.version),CONCAT('HOME_',h.encounter_no),
       h.version,'{}',
       JSON_OBJECT(
         'encounter_no',h.encounter_no,
         'version',h.version,
         'status',h.status,
         'fields',h.fields_json,
         'field_states',h.field_states_json,
         'diagnoses',h.diagnoses_json,
         'primary_diagnosis',h.primary_diagnosis,
         'confirmed_by',h.confirmed_by,
         'confirmed_at_ms',h.confirmed_at_ms,
         'generated_at_ms',h.generated_at_ms,
         'updated_at_ms',h.updated_at_ms,
         'field_updated_at_ms',h.field_updated_at_json
       ),
       'SYSTEM',COALESCE(NULLIF(h.confirmed_by,''),'HOMEPAGE_MIGRATION'),
       '迁移到统一文书模型','[]',h.generated_at_ms
FROM migration_case_homepages h;

INSERT IGNORE INTO audit_events
 (audit_id,actor_id,action,resource_type,resource_id,request_id,details_json,created_at_ms)
SELECT CONCAT('AUD_HPREV_',LEFT(SHA2(r.revision_id,256),32)),
       r.actor_id,'HOMEPAGE_REVISION_IMPORT','homepage',r.encounter_no,r.request_id,
       JSON_OBJECT(
         'revision_id',r.revision_id,
         'version',r.version,
         'reason',r.reason,
         'before_json',r.before_json,
         'after_json',r.after_json,
         'created_at_ms',r.created_at_ms
       ),
       r.created_at_ms
FROM migration_homepage_revisions r;

INSERT IGNORE INTO document_versions
 (version_id,document_id,version_no,sections_json,narrative,source_type,author_id,
  reason,citations_json,created_at_ms)
SELECT CONCAT('HOME_',r.encounter_no,'_V',r.version),
       CONCAT('HOME_',r.encounter_no),r.version,'{}',
       JSON_SET(
         JSON_MERGE_PATCH(
           r.before_json,
           CASE
             WHEN JSON_CONTAINS_PATH(r.after_json,'one','$.status') THEN r.after_json
             ELSE JSON_SET(r.after_json,
               '$.status','DRAFT',
               '$.confirmed_by','',
               '$.confirmed_at_ms',0,
               '$.updated_at_ms',r.created_at_ms)
           END
         ),
         '$.encounter_no',r.encounter_no,
         '$.version',r.version
       ),
       'IMPORT',r.actor_id,r.reason,'[]',r.created_at_ms
FROM (
    SELECT x.*,
           ROW_NUMBER() OVER (
             PARTITION BY x.encounter_no,x.version
             ORDER BY x.created_at_ms DESC,x.revision_id DESC
           ) AS revision_rank
    FROM migration_homepage_revisions x
) r
JOIN inpatient_documents d ON d.document_id=CONCAT('HOME_',r.encounter_no)
WHERE r.revision_rank=1;

SET @insert_homepage_signature = (
    SELECT IF(
        COUNT(*) > 0,
        'INSERT IGNORE INTO document_signatures (signature_id,document_id,version_id,signer_id,statement,content_hash,signed_at_ms,request_id) SELECT CONCAT(''HOME_'',h.encounter_no,''_SIG_'',h.version),CONCAT(''HOME_'',h.encounter_no),CONCAT(''HOME_'',h.encounter_no,''_V'',h.version),h.confirmed_by,''病案首页已确认'',SHA2(v.narrative,256),h.confirmed_at_ms,CONCAT(''HOMEPAGE_MIGRATION_SIG:'',LEFT(h.encounter_no,99)) FROM migration_case_homepages h JOIN document_versions v ON v.version_id=CONCAT(''HOME_'',h.encounter_no,''_V'',h.version) WHERE h.status=''CONFIRMED''',
        'SELECT 1'
    )
    FROM information_schema.TABLES
    WHERE TABLE_SCHEMA=DATABASE()
      AND TABLE_NAME='document_signatures'
);
PREPARE insert_homepage_signature FROM @insert_homepage_signature;
EXECUTE insert_homepage_signature;
DEALLOCATE PREPARE insert_homepage_signature;

DROP TEMPORARY TABLE migration_homepage_revisions;
DROP TEMPORARY TABLE migration_case_homepages;
DROP TABLE IF EXISTS homepage_revisions;
DROP TABLE IF EXISTS case_homepages;
