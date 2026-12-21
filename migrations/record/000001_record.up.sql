-- Run against hospital_record. Event delivery can precede session creation.
CREATE TABLE IF NOT EXISTS doctors (
 doctor_id VARCHAR(64) PRIMARY KEY, username VARCHAR(64) NOT NULL UNIQUE,
 password_hash VARCHAR(255) NOT NULL, name VARCHAR(64) NOT NULL,
 department VARCHAR(64) NOT NULL, title VARCHAR(64) NOT NULL,
 specialties JSON NOT NULL, bio VARCHAR(255) NOT NULL DEFAULT '',
 max_concurrent INT NOT NULL DEFAULT 5, online_status TINYINT NOT NULL DEFAULT 1,
 updated_at_ms BIGINT NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS patient_profiles (
 patient_id VARCHAR(64) PRIMARY KEY, username VARCHAR(64) NOT NULL UNIQUE,
 password_hash VARCHAR(255) NOT NULL, is_profile_initialized TINYINT NOT NULL DEFAULT 0,
 age INT NOT NULL DEFAULT 0, gender VARCHAR(16) NOT NULL DEFAULT 'UNKNOWN',
 allergies JSON NOT NULL, chronic_diseases JSON NOT NULL, updated_at_ms BIGINT NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS consult_sessions (
 session_id VARCHAR(64) PRIMARY KEY, patient_id VARCHAR(64) NOT NULL,
 consult_mode VARCHAR(16) NOT NULL DEFAULT 'AI', doctor_id VARCHAR(64) NOT NULL DEFAULT '',
 doctor_name VARCHAR(64) NOT NULL DEFAULT '', chief_complaint VARCHAR(500) NOT NULL DEFAULT '',
 fsm_state VARCHAR(32) NOT NULL, state_at_ms BIGINT NOT NULL,
 snapshot_json MEDIUMTEXT NULL, diagnosis VARCHAR(255) NOT NULL DEFAULT '',
 advice TEXT NULL, exam_advice_json JSON NULL, exam_at_ms BIGINT NOT NULL DEFAULT 0,
 order_no VARCHAR(64) NOT NULL DEFAULT '', prescription_id VARCHAR(64) NOT NULL DEFAULT '',
 order_at_ms BIGINT NOT NULL DEFAULT 0,
 pickup_code VARCHAR(32) NOT NULL DEFAULT '', order_status VARCHAR(32) NOT NULL DEFAULT '',
 created_at TIMESTAMP(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
 updated_at TIMESTAMP(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
 INDEX patient_history(patient_id,created_at,session_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS processed_events (
 event_id VARCHAR(64) PRIMARY KEY, processed_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS consult_messages (
 id BIGINT AUTO_INCREMENT PRIMARY KEY, session_id VARCHAR(64) NOT NULL,
 event_id VARCHAR(64) NOT NULL, turn_no INT NOT NULL, role VARCHAR(16) NOT NULL,
 fsm_state VARCHAR(32) NOT NULL, content MEDIUMTEXT NOT NULL, tool_call_json JSON NULL,
 media_ids_json JSON NOT NULL, created_at_ms BIGINT NOT NULL,
 INDEX(event_id), INDEX conversation(session_id,turn_no,id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS exam_reports (
 report_id VARCHAR(64) PRIMARY KEY, patient_id VARCHAR(64) NOT NULL,
 session_id VARCHAR(64) NOT NULL DEFAULT '', turn_no INT NOT NULL DEFAULT 0,
 exam_name VARCHAR(255) NOT NULL, summary TEXT NOT NULL, reported_at DATE NULL,
 media_ids_json JSON NOT NULL, created_at_ms BIGINT NOT NULL,
 INDEX reports(patient_id,reported_at,created_at_ms)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS prescriptions (
 prescription_id VARCHAR(64) PRIMARY KEY, session_id VARCHAR(64) NOT NULL,
 prescription_json JSON NOT NULL, total_amount_cents BIGINT NOT NULL,
 created_at_ms BIGINT NOT NULL, INDEX latest(session_id,created_at_ms)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;
