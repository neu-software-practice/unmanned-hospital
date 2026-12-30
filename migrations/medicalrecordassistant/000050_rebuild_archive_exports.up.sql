-- Pre-convergence PDF/PRINT blobs embedded their original render time. After
-- export blobs are removed, rebuild completed tasks once with the deterministic
-- renderer. The audit marker makes repeated make-migrate runs a no-op.
SET @requeue_legacy_archive_exports = (
    SELECT IF(
        COUNT(*) = 0,
        'UPDATE export_tasks SET status=''PENDING'',file_name='''',content_type='''',content_hash='''',content_size=0,error_code='''',started_at_ms=0,completed_at_ms=0,attempts=0,lease_expires_at_ms=0 WHERE status=''READY'' AND export_kind IN (''PDF'',''PRINT'')',
        'SELECT 1'
    )
    FROM audit_events
    WHERE audit_id='AUD_MIGRATION_050_REBUILD_ARCHIVE_EXPORTS'
);
PREPARE requeue_legacy_archive_exports FROM @requeue_legacy_archive_exports;
EXECUTE requeue_legacy_archive_exports;
DEALLOCATE PREPARE requeue_legacy_archive_exports;

INSERT IGNORE INTO audit_events
 (audit_id,actor_id,action,resource_type,resource_id,request_id,details_json,created_at_ms)
VALUES
 ('AUD_MIGRATION_050_REBUILD_ARCHIVE_EXPORTS','MIGRATION_050',
  'LEGACY_ARCHIVE_EXPORT_REBUILD','export_task','pdf_print','MIGRATION_050',
  JSON_OBJECT('reason','rebuild with deterministic archive renderer'),0);
