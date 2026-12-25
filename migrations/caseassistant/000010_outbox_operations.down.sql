DELETE FROM work_dead_letters WHERE task_kind='INPATIENT_OUTBOX';

SET @drop_new_dead_letter_kind_check = (
    SELECT IF(
        COUNT(*) > 0,
        'ALTER TABLE work_dead_letters DROP CHECK chk_work_dead_letter_kind',
        'SELECT 1'
    )
    FROM information_schema.TABLE_CONSTRAINTS
    WHERE CONSTRAINT_SCHEMA=DATABASE()
      AND TABLE_NAME='work_dead_letters'
      AND CONSTRAINT_NAME='chk_work_dead_letter_kind'
      AND CONSTRAINT_TYPE='CHECK'
);
PREPARE drop_new_dead_letter_kind_check FROM @drop_new_dead_letter_kind_check;
EXECUTE drop_new_dead_letter_kind_check;
DEALLOCATE PREPARE drop_new_dead_letter_kind_check;

SET @restore_old_dead_letter_kind_check = (
    SELECT IF(
        COUNT(*) = 0,
        'ALTER TABLE work_dead_letters ADD CONSTRAINT work_dead_letters_chk_1 CHECK (task_kind IN (''DOCUMENT_GENERATION'',''QUALITY_AI'',''EXPORT''))',
        'SELECT 1'
    )
    FROM information_schema.TABLE_CONSTRAINTS
    WHERE CONSTRAINT_SCHEMA=DATABASE()
      AND TABLE_NAME='work_dead_letters'
      AND CONSTRAINT_NAME='work_dead_letters_chk_1'
      AND CONSTRAINT_TYPE='CHECK'
);
PREPARE restore_old_dead_letter_kind_check FROM @restore_old_dead_letter_kind_check;
EXECUTE restore_old_dead_letter_kind_check;
DEALLOCATE PREPARE restore_old_dead_letter_kind_check;
