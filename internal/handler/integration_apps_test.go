package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestIntegrationApplicationCredentialRotation(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(t.TempDir()+"/test.db"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&integrationApp{}, &integrationCredential{}))
	stub := &candyProvisionerStub{}
	h := NewIntegrationAppsHandler(db, stub)
	r := gin.New()
	h.RegisterAdmin(r.Group("/admin"))
	h.RegisterProvisioning(r.Group("/api/v1"))
	call := func(method, path, token, body string, expected int) []byte {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res := httptest.NewRecorder()
		r.ServeHTTP(res, req)
		require.Equal(t, expected, res.Code, res.Body.String())
		return res.Body.Bytes()
	}
	result := func(body []byte, field string) string {
		var raw struct{ Data map[string]any }
		require.NoError(t, json.Unmarshal(body, &raw))
		value, ok := raw.Data[field].(string)
		require.True(t, ok)
		return value
	}
	app := result(call("POST", "/admin/integration-apps", "", `{"name":"Candy","environment":"test"}`, http.StatusCreated), "id")
	secondApp := result(call("POST", "/admin/integration-apps", "", `{"name":"Other","environment":"test"}`, http.StatusCreated), "id")
	firstPath := "/admin/integration-apps/" + app + "/credentials"
	first := call("POST", firstPath, "", "", http.StatusCreated)
	other := call("POST", "/admin/integration-apps/"+secondApp+"/credentials", "", "", http.StatusCreated)
	child := "/api/v1/integrations/spaces/951028aa-f02a-4691-995d-ed461b5b9590"
	call("PUT", child, result(first, "token"), "", http.StatusOK)
	require.Equal(t, app, stub.integration)
	call("PUT", child, result(other, "token"), "", http.StatusOK)
	require.Equal(t, secondApp, stub.integration)
	require.NoError(t, db.AutoMigrate(&types.CandyProvisioning{}, &types.User{}, &types.TenantMember{}))
	require.NoError(t, db.Create(&types.CandyProvisioning{IntegrationID: app, ChildSpaceID: "951028aa-f02a-4691-995d-ed461b5b9590", TenantID: 33, KnowledgeBaseID: "kb"}).Error)
	path := child + "/members/650ad0d1-2124-4557-8436-013ae8be8249"
	call("PUT", path, result(other, "token"), "", 404)
	call("PUT", path, result(first, "token"), "", 204)
	call("PUT", path, result(first, "token"), "", 204)
	var members []types.TenantMember
	require.NoError(t, db.Find(&members).Error)
	require.Len(t, members, 1)
	require.Equal(t, types.TenantRoleContributor, members[0].Role)
	require.Equal(t, uint64(33), members[0].TenantID)
	call("DELETE", path, result(first, "token"), "", 204)
	require.NoError(t, db.Find(&members).Error)
	require.Empty(t, members)
	newKey := call("POST", firstPath, "", "", http.StatusCreated)
	call("DELETE", firstPath+"/"+result(first, "id"), "", "", http.StatusNoContent)
	call("PUT", child, result(first, "token"), "", http.StatusUnauthorized)
	call("PUT", child, result(newKey, "token"), "", http.StatusOK)
	require.Equal(t, app, stub.integration)
}
