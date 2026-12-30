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

func TestPublicSubscriptionIsolatedAndRevocable(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(t.TempDir()+"/test.db"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.User{}, &types.CandyProvisioning{}, &types.TenantAPIKey{}, &types.Organization{}, &types.OrganizationTenantMember{}, &types.KnowledgeBaseShare{}))
	src := "951028aa-f02a-4691-995d-ed461b5b9590"
	dst := "650ad0d1-2124-4557-8436-013ae8be8249"
	t.Setenv("CANDY_PUBLIC_SPACE_ID", src)
	tenant := uint64(12)
	key := types.TenantAPIKey{TenantID: &tenant, KnowledgeBaseIDs: types.StringArray{"private"}}
	require.NoError(t, db.Create(&key).Error)
	require.NoError(t, db.Create(&[]types.CandyProvisioning{
		{IntegrationID: "app", ChildSpaceID: src, TenantID: 11, KnowledgeBaseID: "public", Acknowledged: true},
		{IntegrationID: "app", ChildSpaceID: dst, TenantID: tenant, KnowledgeBaseID: "private", CredentialID: key.ID, Acknowledged: true},
	}).Error)
	h := NewIntegrationAppsHandler(db, nil)
	call := func(app, space string) int {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("PUT", "/", nil)
		c.Params = gin.Params{{Key: "child_space_id", Value: space}}
		c.Set("provisioning_application_id", app)
		h.publicSubscription(c)
		return c.Writer.Status()
	}
	require.Equal(t, 404, call("other", dst))
	require.Equal(t, 404, call("app", src))
	require.Equal(t, 200, call("app", dst))
	require.Equal(t, 200, call("app", dst))
	var shares []types.KnowledgeBaseShare
	require.NoError(t, db.Find(&shares).Error)
	require.Len(t, shares, 1)
	require.Equal(t, types.OrgRoleViewer, shares[0].Permission)
	require.NoError(t, db.First(&key, key.ID).Error)
	require.Equal(t, types.StringArray{"private", "public"}, key.KnowledgeBaseIDs)
	require.NoError(t, db.Delete(&shares[0]).Error)
	require.Equal(t, 404, call("app", dst))
}

func TestPublisherCatalogAndShare(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(t.TempDir()+"/pub.db"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.Tenant{}, &types.KnowledgeBase{}, &types.User{}, &types.CandyProvisioning{}, &types.TenantAPIKey{}, &types.Organization{}, &types.OrganizationTenantMember{}, &types.KnowledgeBaseShare{}))
	src := "951028aa-f02a-4691-995d-ed461b5b9590"
	dst := "650ad0d1-2124-4557-8436-013ae8be8249"
	t.Setenv("CANDY_PUBLIC_SPACE_ID", src)
	require.NoError(t, db.Exec("CREATE TABLE candy_publishers(tenant_id INTEGER,integration_id TEXT)").Error)
	require.NoError(t, db.Exec("INSERT INTO candy_publishers VALUES (13,'app'),(14,'other')").Error)
	require.NoError(t, db.Create(&[]types.Tenant{{ID: 11}, {ID: 12}, {ID: 13}, {ID: 14}}).Error)
	require.NoError(t, db.Create(&[]types.KnowledgeBase{{ID: "math", TenantID: 13}, {ID: "secret", TenantID: 12}, {ID: "tmp", TenantID: 13, IsTemporary: true}}).Error)
	tenant := uint64(12)
	key := types.TenantAPIKey{TenantID: &tenant, KnowledgeBaseIDs: types.StringArray{"secret"}}
	require.NoError(t, db.Create(&key).Error)
	require.NoError(t, db.Create(&[]types.CandyProvisioning{
		{IntegrationID: "app", ChildSpaceID: src, TenantID: 11, KnowledgeBaseID: "public", Acknowledged: true},
		{IntegrationID: "app", ChildSpaceID: dst, TenantID: 12, KnowledgeBaseID: "secret", Acknowledged: true, CredentialID: key.ID},
	}).Error)
	h := NewIntegrationAppsHandler(db, nil)
	r := gin.New()
	r.Use(func(c *gin.Context) { c.Set("provisioning_application_id", "app") }, h.publisherAccess)
	r.GET("/", h.publisherCatalog)
	require.NoError(t, db.Exec("CREATE TABLE candy_subscription_libraries(library_id TEXT PRIMARY KEY,tenant_id INTEGER,integration_id TEXT)").Error)
	require.NoError(t, db.Exec("INSERT INTO candy_subscription_libraries VALUES ('math',13,'app'),('tmp',13,'app'),('secret',12,'other')").Error)
	r.PUT("/:publisher/libraries/:library/register", h.registerPublisherLibrary)
	r.GET("/subscribable", h.subscribableLibraries)
	r.PUT("/subscribe/:library/:child_space_id", h.subscribeLibrary)
	r.GET("/children/:child_space_id", h.publisherShares)
	call := func(method, path string, status int) string {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(method, path, nil))
		require.Equal(t, status, w.Code)
		return w.Body.String()
	}
	call("PUT", "/13/libraries/secret/register", 404)
	call("PUT", "/13/libraries/tmp/register", 404)
	call("PUT", "/12/libraries/secret/register", 404)
	require.NoError(t, db.Exec("DELETE FROM candy_subscription_libraries WHERE library_id = 'math'").Error)
	call("PUT", "/13/libraries/math/register", 200)
	call("PUT", "/13/libraries/math/register", 200)
	call("GET", "/?space=12", 404)
	call("GET", "/?space=14", 404)
	require.NoError(t, db.Exec("CREATE TABLE knowledges (summary_status TEXT,description TEXT,tenant_id INTEGER,knowledge_base_id TEXT,deleted_at DATETIME,title TEXT, file_name TEXT,file_path TEXT,parse_status TEXT,created_at DATETIME,id TEXT)").Error)
	require.NoError(t, db.Exec("INSERT INTO knowledges (tenant_id,knowledge_base_id,title,parse_status) VALUES (13,'math','visible','completed'),(12,'math','hidden','completed')").Error)
	body := call("GET", "/?space=13", 200)
	require.Contains(t, body, `"documents":1`)
	require.Contains(t, body, `"subscribable":true`)
	require.Contains(t, body, "math")
	require.NotContains(t, body, "tmp")
	call("GET", "/subscribable?directory=secret", 404)
	require.NoError(t, db.Exec("UPDATE knowledges SET id='doc',description='摘要',summary_status='completed' WHERE tenant_id=13").Error)
	require.NoError(t, db.Exec("CREATE TABLE knowledge_tags (id TEXT,tenant_id INTEGER,knowledge_base_id TEXT,name TEXT,deleted_at DATETIME)").Error)
	require.NoError(t, db.Exec("CREATE TABLE knowledge_tag_relations (knowledge_id TEXT,tag_id TEXT)").Error)
	require.NoError(t, db.Exec("INSERT INTO knowledge_tags VALUES ('1',13,'math','数学',NULL),('2',12,'math','英语',NULL),('3',13,'math','内部',NULL)").Error)
	require.NoError(t, db.Exec("INSERT INTO knowledge_tag_relations VALUES ('doc','1'),('doc','2'),('doc','3')").Error)
	directory := call("GET", "/subscribable?directory=math", 200)
	require.Contains(t, directory, `"subjects":["数学"]`)
	require.NotContains(t, directory, "内部")
	call("GET", "/subscribable/math/files/unknown", 404)
	call("GET", "/subscribable/secret/files/doc", 404)
	require.Contains(t, directory, "摘要")
	call("GET", "/subscribable/math/files/doc", 404)
	require.Contains(t, directory, "visible")
	require.NotContains(t, directory, "hidden")
	catalog := call("GET", "/subscribable", 200)
	require.Contains(t, catalog, "math")
	require.NotContains(t, catalog, "secret")
	require.NotContains(t, catalog, "tmp")
	require.NotContains(t, call("GET", "/children/"+dst, 200), "math")
	call("PUT", "/subscribe/tmp/"+dst, 404)
	call("PUT", "/subscribe/secret/"+dst, 404)
	call("PUT", "/subscribe/math/"+dst, 200)
	require.Contains(t, call("GET", "/children/"+dst+"?details=1", 200), `"subscriptions":[{"id":"math"`)
	require.Contains(t, call("GET", "/?space=13", 200), `"subscriber_count":1`)
	require.NoError(t, db.Where("knowledge_base_id = ?", "math").Delete(&types.KnowledgeBaseShare{}).Error)
	require.NotContains(t, call("GET", "/children/"+dst, 200), "math")
	require.Contains(t, call("GET", "/children/"+dst+"?details=1", 200), `"subscriptions":[]`)
	require.Contains(t, call("GET", "/?space=13", 200), `"subscriber_count":0`)
	call("PUT", "/subscribe/math/"+dst, 404)
}
