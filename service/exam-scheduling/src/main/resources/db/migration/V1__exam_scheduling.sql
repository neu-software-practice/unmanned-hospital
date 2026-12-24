-- MySQL hospital_triage. Run after schema/navigation-schema.sql.
-- Additive migration only.
CREATE TABLE IF NOT EXISTS ai_triage_exam_tasks (
 task_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin PRIMARY KEY,
 patient_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
 source_system VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
 source_patient_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
 source_order_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NULL,
 source_order_item_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
 source_registration_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NULL,
 exam_item_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
 status VARCHAR(16) NOT NULL DEFAULT 'PENDING',
 ordered_at_ms BIGINT UNSIGNED NOT NULL,
 completed_at_ms BIGINT UNSIGNED NULL,
 synced_at_ms BIGINT UNSIGNED NOT NULL,
 UNIQUE KEY uq_exam_task_source (source_system, source_order_item_id),
 KEY idx_exam_task_patient (patient_id, status, ordered_at_ms),
 CONSTRAINT ck_exam_task_state CHECK (status IN ('PENDING','COMPLETED','CANCELLED')
     AND (completed_at_ms IS NULL OR (status='COMPLETED' AND completed_at_ms>=ordered_at_ms)))
) ENGINE=InnoDB DEFAULT CHARACTER SET utf8mb4;

CREATE TABLE IF NOT EXISTS ai_triage_exam_room_configs (
 location_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin PRIMARY KEY,
 operating_status VARCHAR(16) NOT NULL DEFAULT 'CLOSED',
 active_service_count INT UNSIGNED NOT NULL DEFAULT 0,
 updated_at_ms BIGINT UNSIGNED NOT NULL,
 CONSTRAINT fk_exam_room_location FOREIGN KEY (location_id) REFERENCES ai_triage_navigation_locations(location_id),
 CONSTRAINT ck_exam_room_state CHECK (operating_status IN ('OPEN','CLOSED','SUSPENDED')
     AND (operating_status<>'OPEN' OR active_service_count>0))
) ENGINE=InnoDB DEFAULT CHARACTER SET utf8mb4;

CREATE TABLE IF NOT EXISTS ai_triage_exam_item_locations (
 source_system VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
 exam_item_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
 location_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
 estimated_service_s INT UNSIGNED NOT NULL,
 enabled BOOLEAN NOT NULL DEFAULT TRUE,
 PRIMARY KEY (source_system,exam_item_id,location_id),
 KEY idx_exam_mapping_room (location_id,enabled),
 CONSTRAINT fk_exam_mapping_room FOREIGN KEY (location_id) REFERENCES ai_triage_exam_room_configs(location_id),
 CONSTRAINT ck_exam_mapping_values CHECK (estimated_service_s>0 AND enabled IN (0,1))
) ENGINE=InnoDB DEFAULT CHARACTER SET utf8mb4;

CREATE TABLE IF NOT EXISTS ai_triage_exam_queue_entries (
 queue_entry_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin PRIMARY KEY,
 task_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
 location_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
 status VARCHAR(16) NOT NULL DEFAULT 'WAITING',
 priority SMALLINT UNSIGNED NOT NULL DEFAULT 0,
 joined_at_ms BIGINT UNSIGNED NOT NULL,
 service_started_at_ms BIGINT UNSIGNED NULL,
 service_ended_at_ms BIGINT UNSIGNED NULL,
 active_task_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin GENERATED ALWAYS AS (CASE WHEN status IN ('WAITING','IN_SERVICE') THEN task_id ELSE NULL END) STORED,
 UNIQUE KEY uq_exam_queue_active_task (active_task_id),
 KEY idx_exam_queue_room_order (location_id,status,priority DESC,joined_at_ms,queue_entry_id),
 KEY idx_exam_queue_task (task_id,joined_at_ms),
 CONSTRAINT fk_exam_queue_task FOREIGN KEY (task_id) REFERENCES ai_triage_exam_tasks(task_id),
 CONSTRAINT fk_exam_queue_room FOREIGN KEY (location_id) REFERENCES ai_triage_exam_room_configs(location_id),
 CONSTRAINT ck_exam_queue_state CHECK (
    (status='WAITING' AND service_started_at_ms IS NULL AND service_ended_at_ms IS NULL)
 OR (status='IN_SERVICE' AND service_started_at_ms IS NOT NULL AND service_ended_at_ms IS NULL)
 OR (status='COMPLETED' AND service_started_at_ms IS NOT NULL AND service_ended_at_ms IS NOT NULL)
 OR (status='CANCELLED' AND (service_started_at_ms IS NULL OR service_ended_at_ms IS NOT NULL))),
 CONSTRAINT ck_exam_queue_times CHECK ((service_started_at_ms IS NULL OR service_started_at_ms>=joined_at_ms)
    AND (service_ended_at_ms IS NULL OR service_ended_at_ms>=COALESCE(service_started_at_ms,joined_at_ms)))
) ENGINE=InnoDB DEFAULT CHARACTER SET utf8mb4;

CREATE TABLE IF NOT EXISTS ai_triage_exam_plans (
 plan_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
 revision INT UNSIGNED NOT NULL,
 patient_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
 start_location_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
 status VARCHAR(16) NOT NULL DEFAULT 'DRAFT',
 generated_at_ms BIGINT UNSIGNED NOT NULL,
 navigation_cost_version VARCHAR(64) NOT NULL,
 active_patient_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin GENERATED ALWAYS AS (CASE WHEN status='ACTIVE' THEN patient_id ELSE NULL END) STORED,
 PRIMARY KEY (plan_id,revision),
 UNIQUE KEY uq_exam_plan_active_patient (active_patient_id),
 KEY idx_exam_plan_patient (patient_id,generated_at_ms),
 CONSTRAINT fk_exam_plan_start FOREIGN KEY (start_location_id) REFERENCES ai_triage_navigation_locations(location_id),
 CONSTRAINT ck_exam_plan_values CHECK (revision>0 AND CHAR_LENGTH(navigation_cost_version)>0
    AND status IN ('DRAFT','ACTIVE','SUPERSEDED','COMPLETED','CANCELLED'))
) ENGINE=InnoDB DEFAULT CHARACTER SET utf8mb4;

CREATE TABLE IF NOT EXISTS ai_triage_exam_plan_items (
 plan_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
 revision INT UNSIGNED NOT NULL,
 order_index INT UNSIGNED NOT NULL,
 task_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
 location_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
 estimated_arrival_at_ms BIGINT UNSIGNED NOT NULL,
 estimated_wait_s INT UNSIGNED NOT NULL,
 arrived_at_ms BIGINT UNSIGNED NULL,
 PRIMARY KEY (plan_id,revision,order_index),
 UNIQUE KEY uq_exam_plan_item_task (plan_id,revision,task_id),
 CONSTRAINT fk_exam_plan_item_plan FOREIGN KEY (plan_id,revision) REFERENCES ai_triage_exam_plans(plan_id,revision),
 CONSTRAINT fk_exam_plan_item_task FOREIGN KEY (task_id) REFERENCES ai_triage_exam_tasks(task_id),
 CONSTRAINT fk_exam_plan_item_room FOREIGN KEY (location_id) REFERENCES ai_triage_exam_room_configs(location_id),
 CONSTRAINT ck_exam_plan_item_order CHECK (order_index>0)
) ENGINE=InnoDB DEFAULT CHARACTER SET utf8mb4;
