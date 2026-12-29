SET @ddl = IF(
    (SELECT COUNT(*) FROM information_schema.TABLES
     WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='inpatient_staff_credentials') > 0
    AND (SELECT COUNT(*) FROM information_schema.TABLES
         WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='inpatient_staff') = 0,
    'CREATE OR REPLACE VIEW inpatient_staff AS SELECT credential_id,staff_id,staff_kind,job_role,professional_title,nursing_level,status,permissions_json,valid_from_ms,valid_until_ms,credential_version,reason,created_at_ms FROM inpatient_staff_credentials WHERE active_staff_slot=1',
    'SELECT 1'
);
PREPARE inpatient_staff_view FROM @ddl;
EXECUTE inpatient_staff_view;
DEALLOCATE PREPARE inpatient_staff_view;

SET @ddl = IF(
    (SELECT COUNT(*) FROM information_schema.TABLES
     WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='doctor_ward_assignments') > 0
    AND (SELECT COUNT(*) FROM information_schema.TABLES
         WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='inpatient_staff_ward_assignments') = 0,
    'CREATE OR REPLACE VIEW inpatient_staff_ward_assignments AS SELECT assignment_id,doctor_id AS staff_id,''DOCTOR'' AS staff_kind,ward_id,'''' AS nurse_station_id,assignment_role,JSON_ARRAY() AS scopes_json,active,valid_from_ms,valid_until_ms,''DOCTOR_WARD'' AS source_kind,assignment_id AS source_id FROM doctor_ward_assignments UNION ALL SELECT coverage_id AS assignment_id,staff_id,staff_kind,ward_id,nurse_station_id,coverage_role AS assignment_role,scopes_json,CASE WHEN status=''ACTIVE'' THEN 1 ELSE 0 END AS active,valid_from_ms,valid_until_ms,''TEMPORARY_COVERAGE'' AS source_kind,coverage_id AS source_id FROM temporary_coverage_assignments',
    'SELECT 1'
);
PREPARE inpatient_staff_assignment_view FROM @ddl;
EXECUTE inpatient_staff_assignment_view;
DEALLOCATE PREPARE inpatient_staff_assignment_view;

SET @ddl = IF(
    (SELECT COUNT(*) FROM information_schema.TABLES
     WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='doctor_patient_grants') > 0
    AND (SELECT COUNT(*) FROM information_schema.TABLES
         WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='inpatient_staff_patient_grants') = 0,
    'CREATE OR REPLACE VIEW inpatient_staff_patient_grants AS SELECT grant_id,doctor_id AS staff_id,patient_id,active,valid_until_ms,reason,created_at_ms,updated_at_ms FROM doctor_patient_grants',
    'SELECT 1'
);
PREPARE inpatient_staff_grant_view FROM @ddl;
EXECUTE inpatient_staff_grant_view;
DEALLOCATE PREPARE inpatient_staff_grant_view;
