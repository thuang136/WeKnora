package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type candyProvisionerStub struct {
	integration string
	credential  uint64
	subjects    []string
}

func (s *candyProvisionerStub) Provision(_ context.Context, integration, _ string, subjects ...string) (types.CandyProvisioningResult, error) {
	s.integration = integration
	s.subjects = subjects
	return types.CandyProvisioningResult{TenantID: "42", CredentialID: "7"}, nil
}

func (s *candyProvisionerStub) Acknowledge(_ context.Context, integration, _ string, credential uint64) error {
	s.integration = integration
	s.credential = credential
	return nil
}

func TestCandyProvisioningAuth(t *testing.T) {
	const validToken = "synthetic-candy-integration-secret"
	const endpoint = "/api/v1/integrations/candy/child-spaces/951028aa-f02a-4691-995d-ed461b5b9590"
	stub := &candyProvisionerStub{}
	router := gin.New()
	NewCandyProvisioningHandler(stub, "synthetic-integration", validToken).Register(router.Group("/api/v1"))

	call := func(method, path, bearer, apiKey, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Authorization", bearer)
		req.Header.Set("X-API-Key", apiKey)
		req.Header.Set("Content-Type", "application/json")
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		return res
	}
	require.Equal(t, http.StatusUnauthorized, call("PUT", endpoint, "", "", "").Code)
	require.Equal(t, http.StatusUnauthorized, call("PUT", endpoint, "", validToken, "").Code)
	res := call("PUT", endpoint, "Bearer "+validToken, "", "")
	require.Equal(t, http.StatusOK, res.Code)
	require.Equal(t, "no-store", res.Header().Get("Cache-Control"))
	require.Equal(t, "synthetic-integration", stub.integration)
	require.Empty(t, stub.subjects)
	require.Equal(t, http.StatusOK, call("PUT", endpoint, "Bearer "+validToken, "", `{"subjects":["数学","生物","政治"]}`).Code)
	require.Equal(t, []string{"数学", "生物", "政治"}, stub.subjects)
	require.Equal(t, http.StatusBadRequest, call("PUT", endpoint, "Bearer "+validToken, "", `{"subjects":["数学","数学"]}`).Code)
	require.Equal(t, http.StatusBadRequest, call("PUT", endpoint, "Bearer "+validToken, "", `{"subjects":["任意标签"]}`).Code)

	require.Equal(t, http.StatusNoContent, call("POST", endpoint+"/ack", "Bearer "+validToken, "", `{"credential_id":"7"}`).Code)
	require.EqualValues(t, 7, stub.credential)
}
