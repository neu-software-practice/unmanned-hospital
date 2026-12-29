-- Display content is independent of routable nodes and examination-room mappings.
CREATE TABLE IF NOT EXISTS ai_triage_navigation_places (
    place_id VARCHAR(100) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    name VARCHAR(100) NOT NULL,
    floor SMALLINT NOT NULL,
    description VARCHAR(1000) NOT NULL,
    version BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY (place_id)
) DEFAULT CHARACTER SET utf8mb4;
