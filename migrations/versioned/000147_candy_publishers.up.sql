CREATE TABLE IF NOT EXISTS candy_publishers (tenant_id BIGINT PRIMARY KEY, integration_id VARCHAR(64) NOT NULL, name VARCHAR(100) NOT NULL, UNIQUE(integration_id, name));
CREATE TABLE IF NOT EXISTS candy_subscription_libraries (library_id VARCHAR(36) PRIMARY KEY, tenant_id BIGINT NOT NULL, integration_id VARCHAR(64) NOT NULL);
