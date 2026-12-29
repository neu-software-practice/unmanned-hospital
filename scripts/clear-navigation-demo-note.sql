-- Run against hospital_triage. Only clear the untouched, unsigned demo note.
-- Preserve its encounter, examination orders and payment history.
SET NAMES utf8mb4;

UPDATE ai_triage_encounters e
JOIN ai_triage_appointments a ON a.appointment_id = e.appointment_id
JOIN ai_triage_appointment_visits v ON v.appointment_id = e.appointment_id
SET e.chief_complaint = '', e.present_illness = '', e.treatment = '',
    e.version = e.version + 1
WHERE e.encounter_id = 'ENC_NAVDEMO'
  AND e.appointment_id = 'APPT_NAVDEMO'
  AND a.patient_id = 'P10001'
  AND v.status = 'IN_PROGRESS'
  AND e.version = 0
  AND e.signed_at_ms IS NULL
  AND BINARY e.chief_complaint = BINARY '检查导航演示'
  AND BINARY e.present_illness = BINARY '演示数据'
  AND e.past_history = ''
  AND e.physical_examination = ''
  AND e.diagnosis = ''
  AND BINARY e.treatment = BINARY '按检查导航完成项目';

SELECT ROW_COUNT() AS cleared_demo_notes;
