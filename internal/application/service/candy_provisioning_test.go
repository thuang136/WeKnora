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
		&types.StorageBackend{}, &types.KnowledgeBase{}, &types.TenantAPIKey{}))
	pool, err := db.DB()
	require.NoError(t, err)
	pool.SetMaxOpenConns(1)
	t.Cleanup(func() { require.NoError(t, pool.Close()) })
	svc := NewCandyProvisioningService(db, nil, nil)
	ctx := context.Background()
	const integration = "test"
	const child = "951028aa-f02a-4691-995d-ed461b5b9590"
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
}
