package service

import (
	"context"
	"errors"
	"strconv"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/Tencent/WeKnora/internal/utils"
	"gorm.io/gorm"
)

type CandyProvisioningService struct {
	repo     *repository.CandyProvisioningRepository
	settings interfaces.SystemSettingService
	storage  interfaces.StorageBackendResolver
}

func NewCandyProvisioningService(db *gorm.DB, settings interfaces.SystemSettingService, storage interfaces.StorageBackendResolver) *CandyProvisioningService {
	return &CandyProvisioningService{repo: repository.NewCandyProvisioningRepository(db), settings: settings, storage: storage}
}

func (s *CandyProvisioningService) Provision(ctx context.Context, integrationID, childSpaceID string) (types.CandyProvisioningResult, error) {
	var result types.CandyProvisioningResult
	key := utils.GetAESKey()
	if key == nil {
		return result, errors.New("Candy provisioning requires SYSTEM_AES_KEY")
	}
	err := s.repo.Change(ctx, integrationID, childSpaceID, func(tx *gorm.DB, row *types.CandyProvisioning) error {
		if row.TenantID != 0 {
			return nil
		}
		svc := NewTenantService(repository.NewTenantRepository(tx), repository.NewStorageBackendRepository(tx), s.settings)
		tenant, err := svc.CreateTenant(ctx, &types.Tenant{Name: "Candy " + childSpaceID})
		if err != nil {
			return err
		}
		row.TenantID = tenant.ID
		return nil
	})
	if err != nil {
		return result, err
	}
	err = s.repo.Change(ctx, integrationID, childSpaceID, func(tx *gorm.DB, row *types.CandyProvisioning) error {
		if row.KnowledgeBaseID != "" {
			return nil
		}
		tenantRepo := repository.NewTenantRepository(tx)
		tenant, err := tenantRepo.GetTenantByID(ctx, row.TenantID)
		if err != nil {
			return err
		}
		kbCtx := context.WithValue(ctx, types.TenantIDContextKey, tenant.ID)
		kbCtx = context.WithValue(kbCtx, types.TenantInfoContextKey, tenant)
		svc := knowledgeBaseService{repo: repository.NewKnowledgeBaseRepository(tx), storageResolver: s.storage}
		kb, err := svc.CreateKnowledgeBase(kbCtx, &types.KnowledgeBase{Name: "Candy 资料"})
		if err != nil {
			return err
		}
		row.KnowledgeBaseID = kb.ID
		return nil
	})
	if err != nil {
		return result, err
	}
	err = s.repo.Change(ctx, integrationID, childSpaceID, func(tx *gorm.DB, row *types.CandyProvisioning) error {
		if row.CredentialID == 0 {
			token, err := generateTenantAPIKeyToken()
			if err != nil {
				return err
			}
			secret, err := utils.EncryptAESGCM(token, key)
			if err != nil {
				return err
			}
			credential := types.TenantAPIKey{
				TenantID: &row.TenantID, ScopeType: types.APIKeyScopeTenant, Name: "Candy materials",
				KeyHash: hashTenantAPIKey(token), KnowledgeBaseIDs: types.StringArray{row.KnowledgeBaseID},
				Capabilities: types.StringArray{string(types.APIKeyCapabilityIngest), string(types.APIKeyCapabilityRetrieve)},
			}
			if err := repository.NewTenantAPIKeyRepository(tx).CreateAPIKey(ctx, &credential); err != nil {
				return err
			}
			row.CredentialID = credential.ID
			row.PendingSecret = secret
		}
		result = types.CandyProvisioningResult{
			TenantID: strconv.FormatUint(row.TenantID, 10), KnowledgeBaseID: row.KnowledgeBaseID,
			CredentialID: strconv.FormatUint(row.CredentialID, 10),
		}
		if !row.Acknowledged {
			token, err := utils.DecryptStoredSecret(row.PendingSecret)
			if err != nil {
				return err
			}
			if token == "" {
				return errors.New("Candy provisioning credential is missing")
			}
			result.APIKey = &token
		}
		return nil
	})
	return result, err
}

func (s *CandyProvisioningService) Acknowledge(ctx context.Context, integrationID, childSpaceID string, credentialID uint64) error {
	return s.repo.Change(ctx, integrationID, childSpaceID, func(_ *gorm.DB, row *types.CandyProvisioning) error {
		if credentialID == 0 || row.CredentialID != credentialID {
			return types.ErrCandyCredentialMismatch
		}
		row.PendingSecret = ""
		row.Acknowledged = true
		return nil
	})
}
