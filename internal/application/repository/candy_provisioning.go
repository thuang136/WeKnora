package repository

import (
	"context"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type CandyProvisioningRepository struct {
	db *gorm.DB
}

func NewCandyProvisioningRepository(db *gorm.DB) *CandyProvisioningRepository {
	return &CandyProvisioningRepository{db: db}
}

// Change serializes changes to one binding. The callback must use the
// supplied transaction for resource writes that belong to the same stage.
func (r *CandyProvisioningRepository) Change(
	ctx context.Context, integrationID, childSpaceID string,
	change func(tx *gorm.DB, binding *types.CandyProvisioning) error,
) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		key := types.CandyProvisioning{IntegrationID: integrationID, ChildSpaceID: childSpaceID}
		// Insert first so SQLite obtains its write lock before reading and
		// PostgreSQL serializes callers contending for the same new key.
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&key).Error; err != nil {
			return err
		}
		var binding types.CandyProvisioning
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("integration_id = ? AND child_space_id = ?", integrationID, childSpaceID).
			Take(&binding).Error; err != nil {
			return err
		}
		if err := change(tx, &binding); err != nil {
			return err
		}
		return tx.Model(&key).Updates(map[string]any{
			"tenant_id": binding.TenantID, "knowledge_base_id": binding.KnowledgeBaseID,
			"credential_id": binding.CredentialID, "pending_secret": binding.PendingSecret,
			"acknowledged": binding.Acknowledged,
		}).Error
	})
}
