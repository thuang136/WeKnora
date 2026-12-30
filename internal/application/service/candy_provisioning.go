package service

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/Tencent/WeKnora/internal/utils"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type CandyProvisioningService struct {
	db       *gorm.DB
	repo     *repository.CandyProvisioningRepository
	settings interfaces.SystemSettingService
}

func NewCandyProvisioningService(db *gorm.DB, settings interfaces.SystemSettingService) *CandyProvisioningService {
	return &CandyProvisioningService{db: db, repo: repository.NewCandyProvisioningRepository(db), settings: settings}
}

func (s *CandyProvisioningService) Provision(ctx context.Context, integrationID, childSpaceID string, subjects ...string) (types.CandyProvisioningResult, error) {
	var result types.CandyProvisioningResult
	key := utils.GetAESKey()
	if key == nil {
		return result, errors.New("Candy provisioning requires SYSTEM_AES_KEY")
	}
	models, err := s.sharedModels(ctx)
	if err != nil {
		return result, err
	}
	quota := ResolveDefaultTenantStorageQuota(ctx, s.settings)
	err = s.repo.Change(ctx, integrationID, childSpaceID, func(tx *gorm.DB, row *types.CandyProvisioning) error {
		if row.TenantID != 0 {
			return nil
		}
		svc := NewTenantService(repository.NewTenantRepository(tx), repository.NewStorageBackendRepository(tx), nil)
		tenant, err := svc.CreateTenant(ctx, &types.Tenant{
			Name: "Candy " + childSpaceID, StorageQuota: quota,
			DefaultSettings: &types.DefaultSettings{
				ChatModelID: models[types.ModelTypeKnowledgeQA], RerankModelID: models[types.ModelTypeRerank],
			},
		})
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
		tenantRepo := repository.NewTenantRepository(tx)
		tenant, err := tenantRepo.GetTenantByID(ctx, row.TenantID)
		if err != nil {
			return err
		}
		kbCtx := context.WithValue(ctx, types.TenantIDContextKey, tenant.ID)
		kbCtx = context.WithValue(kbCtx, types.TenantInfoContextKey, tenant)
		svc := knowledgeBaseService{repo: repository.NewKnowledgeBaseRepository(tx), storageResolver: NewStorageBackendService(repository.NewStorageBackendRepository(tx), tx)}
		kb := candyLibrary("Candy 资料", models)
		if row.KnowledgeBaseID == "" {
			created, err := svc.CreateKnowledgeBase(kbCtx, kb)
			if err != nil {
				return err
			}
			row.KnowledgeBaseID = created.ID
		} else {
			// Repair older bindings with no embedding model. Leave configured
			// models intact so an existing vector index is not invalidated.
			if err := tx.Model(&types.KnowledgeBase{}).
				Where("id = ? AND tenant_id = ? AND (embedding_model_id IS NULL OR embedding_model_id = '')", row.KnowledgeBaseID, row.TenantID).
				Update("embedding_model_id", kb.EmbeddingModelID).Error; err != nil {
				return err
			}
		}
		if err := ensureCandyTags(tx, row.TenantID, row.KnowledgeBaseID, subjects); err != nil {
			return err
		}
		agent := types.CustomAgent{
			ID:       uuid.NewSHA1(uuid.NameSpaceOID, []byte("integration-agent:"+row.KnowledgeBaseID)).String(),
			TenantID: row.TenantID, Name: "资料问答",
			Config: types.CustomAgentConfig{
				AgentMode: types.AgentModeQuickAnswer, AccessLevel: types.AssistantAccessReadOnly,
				KBSelectionMode: "selected", KnowledgeBases: []string{row.KnowledgeBaseID},
				ModelID: models[types.ModelTypeKnowledgeQA], RerankModelID: models[types.ModelTypeRerank],
				VLMModelID: models[types.ModelTypeVLLM], ImageUploadEnabled: models[types.ModelTypeVLLM] != "",
				ASRModelID: models[types.ModelTypeASR], AudioUploadEnabled: models[types.ModelTypeASR] != "",
			},
		}
		return tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&agent).Error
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
				Capabilities: types.StringArray{string(types.APIKeyCapabilityIngest), string(types.APIKeyCapabilityRetrieve), string(types.APIKeyCapabilityChat)},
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

func (s *CandyProvisioningService) sharedModels(ctx context.Context) (map[types.ModelType]string, error) {
	var configured []types.Model
	if err := s.db.WithContext(ctx).Select("id", "type").
		Where("is_builtin = ? AND status = ?", true, types.ModelStatusActive).
		Order("is_default DESC, id ASC").Find(&configured).Error; err != nil {
		return nil, err
	}
	result := make(map[types.ModelType]string)
	for _, model := range configured {
		if _, exists := result[model.Type]; !exists {
			result[model.Type] = model.ID
		}
	}
	if result[types.ModelTypeEmbedding] == "" || result[types.ModelTypeKnowledgeQA] == "" {
		return nil, types.ErrIntegrationModelsRequired
	}
	return result, nil
}

func ensureCandyTags(tx *gorm.DB, tenantID uint64, libraryID string, subjects []string) error {
	tagNames := subjects
	if len(tagNames) == 0 {
		tagNames = types.CandySchoolSubjects()
	}
	for i, name := range tagNames {
		var count int64
		if err := tx.Model(&types.KnowledgeTag{}).Where("tenant_id = ? AND knowledge_base_id = ? AND name = ?", tenantID, libraryID, name).Count(&count).Error; err != nil {
			return err
		}
		if count != 0 {
			continue
		}
		tag := types.KnowledgeTag{ID: uuid.NewSHA1(uuid.NameSpaceOID, []byte(libraryID+":"+name)).String(),
			TenantID: tenantID, KnowledgeBaseID: libraryID, Name: name, SortOrder: i}
		if err := tx.Create(&tag).Error; err != nil {
			return err
		}
	}
	return nil
}

func candyLibrary(name string, models map[types.ModelType]string) *types.KnowledgeBase {
	return &types.KnowledgeBase{
		Name: name, EmbeddingModelID: models[types.ModelTypeEmbedding],
		SummaryModelID: models[types.ModelTypeKnowledgeQA],
		// An empty override inherits the configured default language model.
		QuestionGenerationConfig: &types.QuestionGenerationConfig{
			Enabled: true, QuestionCount: 1, CustomInstructions: "面向学生复习学习内容,不要生成答案这样的问题，问题要覆盖学习的内容知识点",
		},
		AutoTagConfig: &types.AutoTagConfig{Enabled: true, MaxTags: 1, SchoolSubjectsOnly: true},
		VLMConfig:     types.VLMConfig{Enabled: models[types.ModelTypeVLLM] != "", ModelID: models[types.ModelTypeVLLM]},
		ASRConfig:     types.ASRConfig{Enabled: models[types.ModelTypeASR] != "", ModelID: models[types.ModelTypeASR]},
	}

}

func (s *CandyProvisioningService) CreatePublisherResource(ctx context.Context, app string, tenantID uint64, name string) (string, error) {
	models, err := s.sharedModels(ctx)
	if err != nil {
		return "", err
	}
	var id string
	quota := ResolveDefaultTenantStorageQuota(ctx, s.settings)
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		repo := repository.NewTenantRepository(tx)
		storage := repository.NewStorageBackendRepository(tx)
		if tenantID == 0 {
			var admins []string
			if err := tx.Model(&types.User{}).Where("is_system_admin = ? AND is_active = ?", true, true).Pluck("id", &admins).Error; err != nil {
				return err
			}
			if len(admins) == 0 {
				return errors.New("publisher requires an active system administrator")
			}
			tenant, err := NewTenantService(repo, storage, nil).CreateTenant(ctx, &types.Tenant{Name: name, StorageQuota: quota, DefaultSettings: &types.DefaultSettings{ChatModelID: models[types.ModelTypeKnowledgeQA], RerankModelID: models[types.ModelTypeRerank]}})
			if err != nil {
				return err
			}
			members := make([]types.TenantMember, 0, len(admins))
			joined := time.Now()
			for _, admin := range admins {
				members = append(members, types.TenantMember{UserID: admin, TenantID: tenant.ID, Role: types.TenantRoleAdmin, Status: types.TenantMemberStatusActive, JoinedAt: joined})
			}
			if err := tx.Create(&members).Error; err != nil {
				return err
			}
			id = strconv.FormatUint(tenant.ID, 10)
			return tx.Exec("INSERT INTO candy_publishers (integration_id,tenant_id,name) VALUES (?,?,?)", app, tenant.ID, name).Error
		}
		var locked types.Tenant
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND status = ?", tenantID, "active").Take(&locked).Error; err != nil {
			return err
		}
		var count int64
		if err := tx.Model(&types.KnowledgeBase{}).Where("tenant_id = ? AND name = ?", tenantID, name).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return gorm.ErrDuplicatedKey
		}
		tenant, err := repo.GetTenantByID(ctx, tenantID)
		if err != nil {
			return err
		}
		kbCtx := context.WithValue(ctx, types.TenantIDContextKey, tenant.ID)
		kbCtx = context.WithValue(kbCtx, types.TenantInfoContextKey, tenant)
		svc := knowledgeBaseService{repo: repository.NewKnowledgeBaseRepository(tx), storageResolver: NewStorageBackendService(storage, tx)}
		kb, err := svc.CreateKnowledgeBase(kbCtx, candyLibrary(name, models))
		if err != nil {
			return err
		}
		if err := ensureCandyTags(tx, tenantID, kb.ID, nil); err != nil {
			return err
		}
		id = kb.ID
		return tx.Exec("INSERT INTO candy_subscription_libraries (library_id,tenant_id,integration_id) VALUES (?,?,?)", id, tenantID, app).Error
	})
	return id, err
}
