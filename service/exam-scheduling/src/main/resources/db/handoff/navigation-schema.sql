-- Apply to hospital_triage after schedule-schema.sql (MySQL 8.0.19+).
CREATE TABLE IF NOT EXISTS ai_triage_navigation_nodes (
    node_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    floor INT NOT NULL,
    x DOUBLE NOT NULL,
    y DOUBLE NOT NULL,
    z DOUBLE NOT NULL,
    node_type VARCHAR(32) NOT NULL,
    PRIMARY KEY (node_id),
    KEY idx_nav_node_floor (floor)
) ENGINE=InnoDB DEFAULT CHARACTER SET utf8mb4;

CREATE TABLE IF NOT EXISTS ai_triage_navigation_locations (
    location_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    name VARCHAR(100) NOT NULL,
    department VARCHAR(100) NULL,
    zone_code VARCHAR(32) NOT NULL,
    location_type VARCHAR(32) NOT NULL,
    position_type VARCHAR(32) NOT NULL,
    node_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    PRIMARY KEY (location_id),
    KEY idx_nav_location_department (department),
    KEY idx_nav_location_node (node_id),
    CONSTRAINT fk_nav_location_node FOREIGN KEY (node_id) REFERENCES ai_triage_navigation_nodes (node_id)
) ENGINE=InnoDB DEFAULT CHARACTER SET utf8mb4;

CREATE TABLE IF NOT EXISTS ai_triage_navigation_edges (
    edge_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    from_node_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    to_node_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    distance_m DOUBLE NOT NULL,
    base_time_s DOUBLE NOT NULL,
    edge_type VARCHAR(16) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    PRIMARY KEY (edge_id),
    UNIQUE KEY uq_nav_edge_direction (from_node_id, to_node_id, edge_type),
    KEY idx_nav_edge_to (to_node_id),
    CONSTRAINT fk_nav_edge_from FOREIGN KEY (from_node_id) REFERENCES ai_triage_navigation_nodes (node_id),
    CONSTRAINT fk_nav_edge_to FOREIGN KEY (to_node_id) REFERENCES ai_triage_navigation_nodes (node_id),
    CONSTRAINT ck_nav_edge_values CHECK (distance_m >= 0 AND base_time_s >= 0 AND enabled IN (0,1)
        AND edge_type IN ('WALK','STAIRS','ELEVATOR') AND from_node_id <> to_node_id)
) ENGINE=InnoDB DEFAULT CHARACTER SET utf8mb4;

CREATE TABLE IF NOT EXISTS ai_triage_navigation_costs (
    from_location_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    to_location_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    distance_m DOUBLE NOT NULL,
    estimated_time_s DOUBLE NOT NULL,
    calculation_version VARCHAR(64) NOT NULL,
    updated_at_ms BIGINT NOT NULL,
    PRIMARY KEY (from_location_id, to_location_id),
    KEY idx_nav_cost_to (to_location_id),
    CONSTRAINT fk_nav_cost_from FOREIGN KEY (from_location_id) REFERENCES ai_triage_navigation_locations (location_id),
    CONSTRAINT fk_nav_cost_to FOREIGN KEY (to_location_id) REFERENCES ai_triage_navigation_locations (location_id),
    CONSTRAINT ck_nav_cost_values CHECK (distance_m >= 0 AND estimated_time_s >= 0 AND updated_at_ms >= 0)
) ENGINE=InnoDB DEFAULT CHARACTER SET utf8mb4;
