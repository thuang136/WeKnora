package service

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/require"
)

type subjectScopeKnowledge struct{ interfaces.KnowledgeService }

func (subjectScopeKnowledge) GetKnowledgeBatch(_ context.Context, tenantID uint64, ids []string) ([]*types.Knowledge, error) {
	found := []*types.Knowledge{}
	for _, id := range ids {
		switch id {
		case "math":
			found = append(found, &types.Knowledge{ID: id, TenantID: tenantID, KnowledgeBaseID: "allowed"})
		case "other":
			found = append(found, &types.Knowledge{ID: id, TenantID: tenantID, KnowledgeBaseID: "outside"})
		}
	}
	return found, nil
}

func TestSubjectQAScopedDocumentsRejectOtherKnowledgeBases(t *testing.T) {
	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(42))
	ctx = types.WithTenantAPIKeyScope(ctx, types.TenantAPIKeyScope{ScopeType: types.APIKeyScopeTenant, KnowledgeBaseIDs: []string{"allowed"}})
	svc := sessionService{knowledgeService: subjectScopeKnowledge{}}
	require.NoError(t, svc.authorizeQARequestTargets(ctx, nil, &types.QARequest{KnowledgeIDs: []string{"math"}}))
	require.Error(t, svc.authorizeQARequestTargets(ctx, nil, &types.QARequest{KnowledgeIDs: []string{"math", "other"}}))
	require.Error(t, svc.authorizeQARequestTargets(ctx, nil, &types.QARequest{KnowledgeIDs: []string{"missing"}}))
	require.Error(t, svc.authorizeQARequestTargets(ctx, []string{"allowed"}, &types.QARequest{KnowledgeIDs: []string{"math"}}))
}
