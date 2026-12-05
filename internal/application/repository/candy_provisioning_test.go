package repository

import (
	"context"
	"errors"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestCandyProvisioningUniqueByIntegration(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(t.TempDir()+"/test.db"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.CandyProvisioning{}))
	repo := NewCandyProvisioningRepository(db)
	ctx := context.Background()
	const childID = "951028aa-f02a-4691-995d-ed461b5b9590"

	for _, integration := range []string{"test", "production"} {
		require.NoError(t, repo.Change(ctx, integration, childID, func(_ *gorm.DB, row *types.CandyProvisioning) error {
			require.Zero(t, row.TenantID)
			row.TenantID = 42
			return nil
		}))
	}
	require.Error(t, repo.Change(ctx, "test", childID, func(_ *gorm.DB, row *types.CandyProvisioning) error {
		require.EqualValues(t, 42, row.TenantID)
		row.KnowledgeBaseID = "incomplete"
		return errors.New("simulated rollback")
	}))
	require.NoError(t, repo.Change(ctx, "test", childID, func(_ *gorm.DB, row *types.CandyProvisioning) error {
		require.Empty(t, row.KnowledgeBaseID)
		return nil
	}))

}
