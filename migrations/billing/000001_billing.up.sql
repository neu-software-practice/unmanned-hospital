CREATE TABLE IF NOT EXISTS patient_accounts (
 patient_id VARCHAR(64) PRIMARY KEY,
 balance_cents BIGINT NOT NULL DEFAULT 0 CHECK (balance_cents >= 0),
 auto_deduct TINYINT NOT NULL DEFAULT 1,
 version BIGINT NOT NULL DEFAULT 1,
 updated_at_ms BIGINT NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS account_ledgers (
 ledger_id VARCHAR(64) PRIMARY KEY,
 biz_no VARCHAR(64) NOT NULL UNIQUE,
 patient_id VARCHAR(64) NOT NULL,
 change_type VARCHAR(32) NOT NULL,
 delta_cents BIGINT NOT NULL,
 balance_after_cents BIGINT NOT NULL,
 related_order_no VARCHAR(64) NOT NULL DEFAULT '',
 channel_trade_no VARCHAR(64) NOT NULL DEFAULT '',
 remark VARCHAR(255) NOT NULL DEFAULT '',
 created_at_ms BIGINT NOT NULL,
 INDEX ledger_history (patient_id, created_at_ms)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS pay_orders (
 order_no VARCHAR(64) PRIMARY KEY,
 prescription_id VARCHAR(64) NOT NULL UNIQUE,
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
 INDEX session_orders (session_id),
 INDEX patient_orders (patient_id),
 CHECK (status NOT IN ('PAID','PICKED_UP','DISPENSE_PENDING','REFUNDED')
        OR balance_paid_cents + channel_paid_cents = total_amount_cents)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;
