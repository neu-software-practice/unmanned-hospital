INSERT IGNORE INTO inpatient_documents
 (document_id,encounter_no,case_no,patient_id,doc_type,title,template_id,template_version,
  current_version,status,created_by,request_id,created_at_ms,updated_at_ms)
SELECT CONCAT('HOME_',h.encounter_no),h.encounter_no,e.case_no,e.patient_id,'HOMEPAGE',
       '病案首页','',0,h.version,
       CASE WHEN h.status='CONFIRMED' THEN 'SIGNED' ELSE 'DRAFT' END,
       COALESCE(NULLIF(h.confirmed_by,''),'HOMEPAGE_MIGRATION'),
       CONCAT('HOMEPAGE_MIGRATION:',LEFT(h.encounter_no,100)),
       h.generated_at_ms,h.updated_at_ms
FROM case_homepages h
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
FROM case_homepages h;

INSERT IGNORE INTO document_signatures
 (signature_id,document_id,version_id,signer_id,statement,content_hash,signed_at_ms,request_id)
SELECT CONCAT('HOME_',h.encounter_no,'_SIG_',h.version),CONCAT('HOME_',h.encounter_no),
       CONCAT('HOME_',h.encounter_no,'_V',h.version),h.confirmed_by,'病案首页已确认',
       SHA2(v.narrative,256),h.confirmed_at_ms,
       CONCAT('HOMEPAGE_MIGRATION_SIG:',LEFT(h.encounter_no,99))
FROM case_homepages h
JOIN document_versions v ON v.version_id=CONCAT('HOME_',h.encounter_no,'_V',h.version)
WHERE h.status='CONFIRMED';

DROP TABLE IF EXISTS homepage_revisions;
DROP TABLE IF EXISTS case_homepages;
