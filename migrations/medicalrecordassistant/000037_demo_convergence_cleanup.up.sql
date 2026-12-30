-- Removed inpatient demo-convergence features. Earlier migrations remain
-- untouched so existing database history stays auditable and reversible.
DROP TABLE IF EXISTS inpatient_billing_jobs;
DROP TABLE IF EXISTS archive_search_index;
DROP TABLE IF EXISTS care_tasks;
DROP TABLE IF EXISTS care_sources;
