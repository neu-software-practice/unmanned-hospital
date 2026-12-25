-- SQLite equivalent of 000002_exam_orders.up.sql. Tests apply this only after
-- translating and executing the original 000001 migration in memory.
BEGIN IMMEDIATE;

CREATE TABLE pay_orders_exam_orders_new (
 order_no VARCHAR(64) PRIMARY KEY,
 prescription_id VARCHAR(64) NULL UNIQUE,
 session_id VARCHAR(64) NOT NULL,
 patient_id VARCHAR(64) NOT NULL,
 items_json JSON NOT NULL,
 total_amount_cents BIGINT NOT NULL CHECK (total_amount_cents > 0),
 balance_paid_cents BIGINT NOT NULL DEFAULT 0,
 channel_paid_cents BIGINT NOT NULL DEFAULT 0,
 status VARCHAR(32) NOT NULL,
 fail_code INT NOT NULL DEFAULT 0,
 channel VARCHAR(32) NOT NULL DEFAULT '',
 channel_trade_no VARCHAR(64) NOT NULL DEFAULT '',
 pickup_code VARCHAR(32) NOT NULL DEFAULT '',
 paid_at_ms BIGINT NOT NULL DEFAULT 0,
 created_at_ms BIGINT NOT NULL,
 updated_at_ms BIGINT NOT NULL,
 order_type VARCHAR(32) NOT NULL DEFAULT 'MEDICATION',
 exam_id VARCHAR(64) NULL,
 exam_name VARCHAR(255) NOT NULL DEFAULT '',
 inpatient_ref VARCHAR(64) NULL,
 CHECK (status NOT IN ('PAID','PICKED_UP','DISPENSE_PENDING','REFUNDED')
        OR balance_paid_cents + channel_paid_cents = total_amount_cents),
 CHECK (order_type IN ('MEDICATION','EXAMINATION','INPATIENT')),
 CHECK (order_type <> 'EXAMINATION'
        OR (prescription_id IS NULL AND exam_id IS NOT NULL AND exam_name <> '')),
 CHECK (order_type <> 'INPATIENT'
        OR (prescription_id IS NULL AND exam_id IS NULL AND inpatient_ref IS NOT NULL AND inpatient_ref <> ''))
);

INSERT INTO pay_orders_exam_orders_new (
 order_no,prescription_id,session_id,patient_id,items_json,total_amount_cents,
 balance_paid_cents,channel_paid_cents,status,fail_code,channel,channel_trade_no,pickup_code,
 paid_at_ms,created_at_ms,updated_at_ms,order_type,exam_id,exam_name,inpatient_ref
)
SELECT order_no,prescription_id,session_id,patient_id,items_json,total_amount_cents,
 balance_paid_cents,channel_paid_cents,status,fail_code,channel,channel_trade_no,pickup_code,
 paid_at_ms,created_at_ms,updated_at_ms,'MEDICATION',NULL,'',NULL
FROM pay_orders;

DROP TABLE pay_orders;
ALTER TABLE pay_orders_exam_orders_new RENAME TO pay_orders;
CREATE INDEX session_orders ON pay_orders(session_id);
CREATE INDEX patient_orders ON pay_orders(patient_id);
CREATE UNIQUE INDEX uniq_pay_orders_exam_id ON pay_orders(exam_id);
CREATE UNIQUE INDEX uniq_pay_orders_inpatient_ref ON pay_orders(inpatient_ref);
CREATE INDEX idx_pay_orders_patient_created ON pay_orders(patient_id, created_at_ms, order_no);
CREATE INDEX idx_pay_orders_session_type ON pay_orders(session_id, order_type, status);

COMMIT;
