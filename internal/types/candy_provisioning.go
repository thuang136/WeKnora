package types

import "errors"

// CandyProvisioning tracks one child space owned by an authenticated integration.
type CandyProvisioning struct {
	IntegrationID   string `gorm:"size:64;primaryKey" json:"-"`
	ChildSpaceID    string `gorm:"size:36;primaryKey" json:"-"`
	TenantID        uint64 `gorm:"not null;default:0"`
	KnowledgeBaseID string `gorm:"size:36;not null;default:''"`
	CredentialID    uint64 `gorm:"not null;default:0"`
	PendingSecret   string `gorm:"type:text;not null" json:"-"`
	Acknowledged    bool   `gorm:"not null;default:false"`
}

var (
	ErrCandyProvisionPending   = errors.New("provisioning in progress")
	ErrCandyCredentialMismatch = errors.New("credential does not match provisioning")
)

type CandyProvisioningResult struct {
	TenantID        string  `json:"tenant_id"`
	KnowledgeBaseID string  `json:"knowledge_base_id"`
	CredentialID    string  `json:"credential_id"`
	APIKey          *string `json:"api_key"`
}

var ErrIntegrationModelsRequired = errors.New("shared embedding and conversation models are required")
