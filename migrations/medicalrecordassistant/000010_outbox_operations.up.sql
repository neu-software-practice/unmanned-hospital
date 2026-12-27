SET @drop_old_dead_letter_kind_check = (
    SELECT IF(
        COUNT(*) > 0,
        'ALTER TABLE work_dead_letters DROP CHECK work_dead_letters_chk_1',
        'SELECT 1'
    )
    FROM information_schema.TABLE_CONSTRAINTS
    WHERE CONSTRAINT_SCHEMA=DATABASE()
      AND TABLE_NAME='work_dead_letters'
      AND CONSTRAINT_NAME='work_dead_letters_chk_1'
      AND CONSTRAINT_TYPE='CHECK'
);
PREPARE drop_old_dead_letter_kind_check FROM @drop_old_dead_letter_kind_check;
EXECUTE drop_old_dead_letter_kind_check;
DEALLOCATE PREPARE drop_old_dead_letter_kind_check;

SET @add_dead_letter_kind_check = (
    SELECT IF(
        COUNT(*) = 0,
        'ALTER TABLE work_dead_letters ADD CONSTRAINT chk_work_dead_letter_kind CHECK (task_kind IN (''DOCUMENT_GENERATION'',''QUALITY_AI'',''EXPORT'',''INPATIENT_OUTBOX''))',
        'SELECT 1'
    )
    FROM information_schema.TABLE_CONSTRAINTS
    WHERE CONSTRAINT_SCHEMA=DATABASE()
      AND TABLE_NAME='work_dead_letters'
      AND CONSTRAINT_NAME='chk_work_dead_letter_kind'
      AND CONSTRAINT_TYPE='CHECK'
);
PREPARE add_dead_letter_kind_check FROM @add_dead_letter_kind_check;
EXECUTE add_dead_letter_kind_check;
DEALLOCATE PREPARE add_dead_letter_kind_check;
