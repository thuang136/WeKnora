CREATE TABLE IF NOT EXISTS candy_provisionings (
    integration_id VARCHAR(64) NOT NULL,
    child_space_id VARCHAR(36) NOT NULL,
    tenant_id BIGINT NOT NULL DEFAULT 0,
    knowledge_base_id VARCHAR(36) NOT NULL DEFAULT '',
    credential_id BIGINT NOT NULL DEFAULT 0,
    pending_secret TEXT NOT NULL,
    acknowledged BOOLEAN NOT NULL DEFAULT FALSE,
    PRIMARY KEY (integration_id, child_space_id)
);
