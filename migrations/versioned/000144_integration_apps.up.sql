CREATE TABLE IF NOT EXISTS integration_apps (
  id VARCHAR(36) PRIMARY KEY,
  name VARCHAR(128) NOT NULL,
  environment VARCHAR(16) NOT NULL,
  enabled BOOLEAN NOT NULL
);
CREATE TABLE IF NOT EXISTS integration_credentials (
  id VARCHAR(36) PRIMARY KEY,
  application_id VARCHAR(36) NOT NULL REFERENCES integration_apps(id),
  token_hash VARCHAR(64) NOT NULL UNIQUE,
  created_at TIMESTAMP NOT NULL,
  revoked_at TIMESTAMP
);
CREATE INDEX IF NOT EXISTS idx_integration_credentials_application_id ON integration_credentials(application_id);
