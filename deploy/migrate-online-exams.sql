-- Existing installations only. Spring creates fresh tables with a nullable
-- appointment_id. Keep the unique key and the FK for outpatient appointments.
SET @online_exam_ddl = IF(
    EXISTS (SELECT 1 FROM information_schema.columns
             WHERE table_schema = DATABASE() AND table_name = 'ai_triage_encounters'
               AND column_name = 'appointment_id' AND is_nullable = 'NO'),
    'ALTER TABLE ai_triage_encounters MODIFY COLUMN appointment_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NULL',
    'SELECT 1');
PREPARE online_exam_change FROM @online_exam_ddl;
EXECUTE online_exam_change;
DEALLOCATE PREPARE online_exam_change;
