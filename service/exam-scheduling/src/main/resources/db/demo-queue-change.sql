-- Remove the four demo CT waiting patients before completing the current patient exam.
-- A's next optimization observes the shorter CT queue; whether order changes depends on costs.
UPDATE ai_triage_exam_queue_entries SET status='CANCELLED'
 WHERE queue_entry_id IN ('DEMO_Q_CT_1','DEMO_Q_CT_2','DEMO_Q_CT_3','DEMO_Q_CT_4') AND task_id IN ('QUEUE_CT_1','QUEUE_CT_2','QUEUE_CT_3','QUEUE_CT_4') AND status='WAITING';
