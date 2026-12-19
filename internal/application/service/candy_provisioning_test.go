package service

import (
	"context"
	"strconv"
	"sync"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestCandyProvisioningAckReplay(t *testing.T) {
	t.Setenv("SYSTEM_AES_KEY", "synthetic-test-key-32-bytes-long")
	t.Setenv("STORAGE_TYPE", "local")
	db, err := gorm.Open(sqlite.Open(t.TempDir()+"/provisioning.db"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.CandyProvisioning{}, &types.Tenant{},
		&types.StorageBackend{}, &types.KnowledgeBase{}, &types.TenantAPIKey{}, &types.Model{}, &types.CustomAgent{}, &types.KnowledgeTag{}))
	pool, err := db.DB()
	require.NoError(t, err)
	pool.SetMaxOpenConns(1)
	t.Cleanup(func() { require.NoError(t, pool.Close()) })
	svc := NewCandyProvisioningService(db, nil)
	ctx := context.Background()
	const integration = "test"
	const child = "951028aa-f02a-4691-995d-ed461b5b9590"
	_, err = svc.Provision(ctx, integration, child)
	require.ErrorIs(t, err, types.ErrIntegrationModelsRequired)
	for _, modelType := range []types.ModelType{types.ModelTypeEmbedding, types.ModelTypeKnowledgeQA, types.ModelTypeRerank} {
		require.NoError(t, db.Create(&types.Model{
			ID: string(modelType), Type: modelType, Name: string(modelType), TenantID: types.DefaultBuiltinModelTenantID,
			IsBuiltin: true, IsDefault: true, Status: types.ModelStatusActive,
		}).Error)
	}
	var wg sync.WaitGroup
	var results [2]types.CandyProvisioningResult
	var provisionErrors [2]error
	for i := range results {
		wg.Go(func() {
			results[i], provisionErrors[i] = svc.Provision(ctx, integration, child)
		})
	}
	wg.Wait()
	require.NoError(t, provisionErrors[0])
	require.NoError(t, provisionErrors[1])
	first := results[0]
	require.NotNil(t, first.APIKey)
	require.Equal(t, first, results[1])
	var tenants, bases, keys int64
	require.NoError(t, db.Model(&types.Tenant{}).Count(&tenants).Error)
	require.NoError(t, db.Model(&types.KnowledgeBase{}).Count(&bases).Error)
	require.NoError(t, db.Model(&types.TenantAPIKey{}).Count(&keys).Error)
	require.EqualValues(t, 1, tenants)
	require.EqualValues(t, 1, bases)
	require.EqualValues(t, 1, keys)
	var kb types.KnowledgeBase
	require.NoError(t, db.First(&kb, "id = ?", first.KnowledgeBaseID).Error)
	require.Equal(t, "Embedding", kb.EmbeddingModelID)
	require.NotNil(t, kb.QuestionGenerationConfig)
	require.True(t, kb.QuestionGenerationConfig.Enabled)
	require.Equal(t, 1, kb.QuestionGenerationConfig.QuestionCount)
	require.Equal(t, "面向学生复习学习内容,不要生成答案这样的问题，问题要覆盖学习的内容知识点", kb.QuestionGenerationConfig.CustomInstructions)
	require.Empty(t, kb.QuestionGenerationConfig.ModelID)
	require.Equal(t, "KnowledgeQA", kb.SummaryModelID)
	require.NotNil(t, kb.AutoTagConfig)
	require.True(t, kb.AutoTagConfig.Enabled)
	require.True(t, kb.AutoTagConfig.SchoolSubjectsOnly)
	require.Equal(t, 1, kb.AutoTagConfig.MaxTags)
	var tags []types.KnowledgeTag
	require.NoError(t, db.Where("knowledge_base_id = ?", kb.ID).Order("sort_order").Find(&tags).Error)
	require.Len(t, tags, 3)
	var tenant types.Tenant
	require.NoError(t, db.First(&tenant, kb.TenantID).Error)
	require.NotNil(t, tenant.DefaultSettings)
	require.Equal(t, "KnowledgeQA", tenant.DefaultSettings.ChatModelID)
	require.Equal(t, "Rerank", tenant.DefaultSettings.RerankModelID)
	var agent types.CustomAgent
	require.NoError(t, db.First(&agent, "tenant_id = ?", kb.TenantID).Error)
	require.Equal(t, []string{kb.ID}, agent.Config.KnowledgeBases)
	require.Equal(t, "KnowledgeQA", agent.Config.ModelID)
	credentialID, err := strconv.ParseUint(first.CredentialID, 10, 64)
	require.NoError(t, err)
	require.ErrorIs(t, svc.Acknowledge(ctx, "other", child, credentialID), types.ErrCandyCredentialMismatch)
	require.NoError(t, svc.Acknowledge(ctx, integration, child, credentialID))
	require.NoError(t, svc.Acknowledge(ctx, integration, child, credentialID))
	final, err := svc.Provision(ctx, integration, child)
	require.NoError(t, err)
	require.Equal(t, first.TenantID, final.TenantID)
	require.Equal(t, first.KnowledgeBaseID, final.KnowledgeBaseID)
	require.Equal(t, first.CredentialID, final.CredentialID)
	require.Nil(t, final.APIKey)
	var stored types.TenantAPIKey
	require.NoError(t, db.First(&stored, credentialID).Error)
	require.Empty(t, stored.APIKey)
	require.Equal(t, hashTenantAPIKey(*first.APIKey), stored.KeyHash)
	require.Equal(t, types.StringArray{first.KnowledgeBaseID}, stored.KnowledgeBaseIDs)

	selected, err := svc.Provision(ctx, integration, "4f1d830e-0b57-4ed2-a399-79c0bd8f2d97", "数学", "英语")
	require.NoError(t, err)
	var selectedKB types.KnowledgeBase
	require.NoError(t, db.First(&selectedKB, "id = ?", selected.KnowledgeBaseID).Error)
	require.True(t, selectedKB.AutoTagConfig.Enabled)
	require.True(t, selectedKB.AutoTagConfig.SchoolSubjectsOnly)
	require.Equal(t, 1, selectedKB.AutoTagConfig.MaxTags)
	var selectedTags []string
	require.NoError(t, db.Model(&types.KnowledgeTag{}).Where("knowledge_base_id = ?", selectedKB.ID).
		Order("sort_order").Pluck("name", &selectedTags).Error)
	require.Equal(t, []string{"数学", "英语"}, selectedTags)
}
