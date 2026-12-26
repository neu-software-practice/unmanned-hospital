DELETE FROM agent_capability_versions
WHERE capability_id IN (
  'doctor.treatment_context.read',
  'doctor.treatment_record.generate',
  'doctor.inpatient.archive'
)
  AND capability_version = 1
  AND review_id = 'TREATMENT-WORKFLOW-V1';
