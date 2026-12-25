CREATE TABLE IF NOT EXISTS ai_triage_medicine_articles (
    medicine_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    latest_version INT NOT NULL,
    published_version INT,
    demo BOOLEAN NOT NULL DEFAULT FALSE,
    PRIMARY KEY (medicine_id)
) DEFAULT CHARACTER SET utf8mb4;

CREATE TABLE IF NOT EXISTS ai_triage_medicine_interactions (
    medicine_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    related_medicine_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    interaction_level VARCHAR(16) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    description TEXT NOT NULL,
    source_title VARCHAR(200) NOT NULL,
    updated_at_ms BIGINT NOT NULL,
    PRIMARY KEY (medicine_id, related_medicine_id),
    FOREIGN KEY (medicine_id) REFERENCES ai_triage_medicine_articles (medicine_id),
    FOREIGN KEY (related_medicine_id) REFERENCES ai_triage_medicine_articles (medicine_id)
) DEFAULT CHARACTER SET utf8mb4;

CREATE TABLE IF NOT EXISTS ai_triage_medicine_versions (
    medicine_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    version_no INT NOT NULL,
    status VARCHAR(24) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    generic_name VARCHAR(160) NOT NULL,
    brand_names VARCHAR(500),
    aliases VARCHAR(1000),
    ingredient TEXT,
    strength VARCHAR(160),
    dosage_form VARCHAR(100),
    route VARCHAR(100),
    common_uses TEXT,
    directions TEXT NOT NULL,
    pediatric_guidance TEXT,
    contraindications TEXT,
    precautions TEXT,
    storage TEXT,
    interaction_notes TEXT,
    source_title VARCHAR(200) NOT NULL,
    source_url VARCHAR(500),
    source_note TEXT,
    updated_at_ms BIGINT NOT NULL,
    updated_by VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    reviewed_by VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin,
    review_note VARCHAR(500),
    PRIMARY KEY (medicine_id, version_no),
    FOREIGN KEY (medicine_id) REFERENCES ai_triage_medicine_articles (medicine_id)
) DEFAULT CHARACTER SET utf8mb4;

CREATE TABLE IF NOT EXISTS ai_triage_medicine_adverse_reactions (
    medicine_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    version_no INT NOT NULL,
    adverse_reactions TEXT NOT NULL,
    PRIMARY KEY (medicine_id, version_no),
    FOREIGN KEY (medicine_id, version_no) REFERENCES ai_triage_medicine_versions (medicine_id, version_no)
) DEFAULT CHARACTER SET utf8mb4;
