DROP TABLE IF EXISTS attending_doctor_changes;
DROP TABLE IF EXISTS temporary_coverage_assignments;
DROP TABLE IF EXISTS ward_shift_schedules;
DROP TABLE IF EXISTS clinical_handovers;
DROP TABLE IF EXISTS nursing_tasks;
DROP TABLE IF EXISTS patient_nursing_levels;
DROP TABLE IF EXISTS ward_standards;
DROP TABLE IF EXISTS inpatient_staff_credentials;
DROP TABLE IF EXISTS nurse_stations;

ALTER TABLE beds
    DROP INDEX idx_beds_nurse_station_status,
    DROP COLUMN nurse_station_id;
