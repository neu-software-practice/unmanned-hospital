DROP TABLE IF EXISTS inpatient_lifecycle_events;
DROP TABLE IF EXISTS bed_cleaning_tasks;
DROP TABLE IF EXISTS bed_waitlist_entries;
DROP TABLE IF EXISTS bed_reservations;
DROP TABLE IF EXISTS pre_admissions;

UPDATE beds SET status='AVAILABLE' WHERE status='RESERVED';
SET @drop_new_bed_status_check = (
    SELECT IF(
        COUNT(*) > 0,
        'ALTER TABLE beds DROP CHECK chk_bed_status',
        'SELECT 1'
    )
    FROM information_schema.TABLE_CONSTRAINTS
    WHERE CONSTRAINT_SCHEMA=DATABASE()
      AND TABLE_NAME='beds'
      AND CONSTRAINT_NAME='chk_bed_status'
      AND CONSTRAINT_TYPE='CHECK'
);
PREPARE drop_new_bed_status_check FROM @drop_new_bed_status_check;
EXECUTE drop_new_bed_status_check;
DEALLOCATE PREPARE drop_new_bed_status_check;

SET @restore_old_bed_status_check = (
    SELECT IF(
        COUNT(*) = 0,
        'ALTER TABLE beds ADD CONSTRAINT beds_chk_1 CHECK (status IN (''AVAILABLE'',''OCCUPIED'',''CLEANING'',''DISABLED'',''MAINTENANCE''))',
        'SELECT 1'
    )
    FROM information_schema.TABLE_CONSTRAINTS
    WHERE CONSTRAINT_SCHEMA=DATABASE()
      AND TABLE_NAME='beds'
      AND CONSTRAINT_NAME='beds_chk_1'
      AND CONSTRAINT_TYPE='CHECK'
);
PREPARE restore_old_bed_status_check FROM @restore_old_bed_status_check;
EXECUTE restore_old_bed_status_check;
DEALLOCATE PREPARE restore_old_bed_status_check;
