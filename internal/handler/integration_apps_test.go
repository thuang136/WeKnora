package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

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
	newKey := call("POST", firstPath, "", "", http.StatusCreated)
	call("DELETE", firstPath+"/"+result(first, "id"), "", "", http.StatusNoContent)
	call("PUT", child, result(first, "token"), "", http.StatusUnauthorized)
	call("PUT", child, result(newKey, "token"), "", http.StatusOK)
	require.Equal(t, app, stub.integration)
}
