package handler

import (
	"context"
	"errors"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

type publisherItem struct {
	Count int64  `json:"count"`
	ID    uint64 `json:"id,string"`
	Name  string `json:"name"`
}

func publisherLibraries(db *gorm.DB, id uint64) *gorm.DB {
	return db.Model(&types.KnowledgeBase{}).Where("tenant_id = ? AND (is_temporary = ? OR is_temporary IS NULL)", id, false)
}
func (h *IntegrationAppsHandler) publisherAccess(c *gin.Context) {
	app := c.GetString("provisioning_application_id")
	source := os.Getenv("CANDY_PUBLIC_SPACE_ID")
	db := h.db.WithContext(c.Request.Context())
	var root types.CandyProvisioning
	if _, err := uuid.Parse(source); err != nil || app == "" || db.Where("integration_id = ? AND child_space_id = ? AND acknowledged = ? AND tenant_id > 0", app, source, true).Take(&root).Error != nil {
		c.AbortWithStatus(404)
		return
	}
	items := []publisherItem{}
	if err := db.Model(&types.Tenant{}).Select("id,name").Where("status = ? AND (id = ? OR id IN (SELECT tenant_id FROM candy_publishers WHERE integration_id = ?))", "active", root.TenantID, app).Order("id").Find(&items).Error; err != nil {
		c.AbortWithStatus(503)
		return
	}
	raw := c.Param("publisher")
	if raw == "" && c.Request.Method == "GET" {
		raw = c.Query("space")
	}
	selected := root.TenantID
	if raw != "" {
		id, err := strconv.ParseUint(raw, 10, 64)
		if err != nil || id == 0 || strconv.FormatUint(id, 10) != raw {
			c.AbortWithStatus(404)
			return
		}
		selected = id
	}
	for _, item := range items {
		if item.ID == selected {
			c.Set("rootPublisher", root)
			c.Set("publisher", selected)
			c.Set("publishers", items)
			c.Next()
			return
		}
	}
	c.AbortWithStatus(404)
}

// Use the same viewer grants and credential scope for counts and child details.
func publisherSubscriptions(db *gorm.DB, c *gin.Context) *gorm.DB {
	scope := "jsonb_exists(k.knowledge_base_ids, kb_shares.knowledge_base_id)"
	if db.Dialector.Name() == "sqlite" {
		scope = "EXISTS (SELECT 1 FROM json_each(k.knowledge_base_ids) WHERE value = kb_shares.knowledge_base_id)"
	}
	return db.Model(&types.KnowledgeBaseShare{}).
		Joins("JOIN organizations o ON o.id = kb_shares.organization_id AND o.deleted_at IS NULL AND o.owner_tenant_id = kb_shares.source_tenant_id").
		Joins("JOIN organization_tenant_members m ON m.organization_id = o.id AND m.role = 'viewer'").
		Joins("JOIN candy_provisionings p ON p.tenant_id = m.tenant_id AND p.integration_id = ? AND p.acknowledged = ? AND p.child_space_id <> ?", c.GetString("provisioning_application_id"), true, c.MustGet("rootPublisher").(types.CandyProvisioning).ChildSpaceID).
		Joins("JOIN tenant_api_keys k ON k.id = p.credential_id AND k.tenant_id = p.tenant_id AND k.revoked_at IS NULL").
		Where("kb_shares.permission = 'viewer'").Where(scope)
}

func (h *IntegrationAppsHandler) publisherCatalog(c *gin.Context) {
	id := c.GetUint64("publisher")
	db := h.db.WithContext(c.Request.Context())
	spaces := c.MustGet("publishers").([]publisherItem)
	ids := make([]uint64, len(spaces))
	for i, item := range spaces {
		ids[i] = item.ID
	}
	var counts []struct {
		TenantID uint64
		Total    int64
	}
	if err := db.Model(&types.KnowledgeBase{}).Select("tenant_id,count(*) AS total").Where("tenant_id IN ? AND (is_temporary = ? OR is_temporary IS NULL)", ids, false).Group("tenant_id").Scan(&counts).Error; err != nil {
		c.Status(503)
		return
	}
	totals := map[uint64]int64{}
	for _, v := range counts {
		totals[v.TenantID] = v.Total
	}
	for i := range spaces {
		spaces[i].Count = totals[spaces[i].ID]
	}
	libs := []struct {
		ID              string    `json:"id"`
		Name            string    `json:"name"`
		UpdatedAt       time.Time `json:"updated_at"`
		SubscriberCount int64     `json:"subscriber_count"`
		Documents       int64     `json:"documents"`
		Subscribable    bool      `json:"subscribable"`
	}{}
	docs := db.Model(&types.Knowledge{}).Select("COUNT(*)").Where("tenant_id = ? AND knowledge_base_id = knowledge_bases.id", id)
	managed := db.Table("candy_subscription_libraries").Select("library_id").Where("tenant_id = ? AND integration_id = ?", id, c.GetString("provisioning_application_id"))
	subs := publisherSubscriptions(db, c).Select("COUNT(DISTINCT p.child_space_id)").Where("kb_shares.source_tenant_id = ? AND kb_shares.knowledge_base_id = knowledge_bases.id", id)
	if err := publisherLibraries(db, id).Select("id,name,updated_at,(?) AS documents,id IN (?) AS subscribable,(?) AS subscriber_count", docs, managed, subs).Order("created_at DESC,id").Find(&libs).Error; err != nil {
		c.Status(503)
		return
	}
	root := c.MustGet("rootPublisher").(types.CandyProvisioning)
	if id == root.TenantID {
		var key types.TenantAPIKey
		err := db.Where("id = ? AND tenant_id = ? AND revoked_at IS NULL", root.CredentialID, id).Take(&key).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			c.Status(503)
			return
		}
		for i := range libs {
			libs[i].Subscribable = libs[i].Subscribable || slices.Contains(key.KnowledgeBaseIDs, libs[i].ID)
		}
	}
	c.JSON(200, gin.H{"spaces": spaces, "weknora_space_id": strconv.FormatUint(id, 10), "libraries": libs})
}
func (h *IntegrationAppsHandler) createPublisherResource(c *gin.Context) {
	var body struct {
		Name string `json:"name"`
	}
	if c.ShouldBindJSON(&body) != nil {
		c.Status(400)
		return
	}
	name := strings.TrimSpace(body.Name)
	if name == "" || utf8.RuneCountInString(name) > 100 {
		c.Status(422)
		return
	}
	var tenant uint64
	if c.Param("publisher") != "" {
		tenant = c.GetUint64("publisher")
	} else {
		for _, item := range c.MustGet("publishers").([]publisherItem) {
			if item.Name == name {
				c.Status(409)
				return
			}
		}
	}
	svc, ok := h.provisioner.(interface {
		CreatePublisherResource(context.Context, string, uint64, string) (string, error)
	})
	if !ok {
		c.Status(503)
		return
	}
	id, err := svc.CreatePublisherResource(c.Request.Context(), c.GetString("provisioning_application_id"), tenant, name)
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		c.Status(409)
		return
	}
	if err != nil {
		c.Status(503)
		return
	}
	c.JSON(201, gin.H{"id": id, "name": name})
}

func subscriptionCatalog(db *gorm.DB, c *gin.Context) *gorm.DB {
	ids := []uint64{}
	for _, item := range c.MustGet("publishers").([]publisherItem) {
		ids = append(ids, item.ID)
	}
	return db.Model(&types.KnowledgeBase{}).
		Joins("JOIN candy_subscription_libraries l ON l.library_id = knowledge_bases.id AND l.tenant_id = knowledge_bases.tenant_id").
		Where("l.integration_id = ? AND l.tenant_id IN ? AND (is_temporary = ? OR is_temporary IS NULL)", c.GetString("provisioning_application_id"), ids, false)
}
func (h *IntegrationAppsHandler) subscribableLibraries(c *gin.Context) {
	libs := []struct {
		ID          string `json:"id"`
		Name        string `json:"name"`
		Publisher   string `json:"publisher"`
		PublisherID uint64 `json:"publisher_id,string"`
	}{}
	err := subscriptionCatalog(h.db.WithContext(c.Request.Context()), c).
		Joins("JOIN tenants t ON t.id = l.tenant_id").
		Select("knowledge_bases.id,knowledge_bases.name,t.name AS publisher,t.id AS publisher_id").Order("t.id,knowledge_bases.created_at DESC").Find(&libs).Error
	if err != nil {
		c.Status(503)
		return
	}
	result := gin.H{"items": libs, "default_publisher": strconv.FormatUint(c.MustGet("rootPublisher").(types.CandyProvisioning).TenantID, 10)}
	if selected := c.Query("directory"); selected != "" {
		var tenant uint64
		for _, lib := range libs {
			if lib.ID == selected {
				tenant = lib.PublisherID
				break
			}
		}
		if tenant == 0 {
			c.Status(404)
			return
		}
		type directoryItem struct {
			Summary       string   `json:"summary"`
			SummaryStatus string   `json:"summary_status"`
			ID            string   `json:"id"`
			Filename      string   `json:"filename"`
			Title         string   `json:"title"`
			Subjects      []string `json:"subjects"`
		}
		var rows []struct{ ID, Title, Subject, Filename, Summary, SummaryStatus string }
		err := h.db.WithContext(c.Request.Context()).Model(&types.Knowledge{}).
			Select("knowledges.id, knowledges.summary_status, CASE WHEN knowledges.summary_status='completed' THEN knowledges.description ELSE '' END AS summary, knowledges.file_name AS filename, COALESCE(NULLIF(knowledges.title,''),NULLIF(knowledges.file_name,''),'资料') AS title, COALESCE(t.name,'') AS subject").
			Joins("LEFT JOIN knowledge_tag_relations r ON r.knowledge_id = knowledges.id").
			Joins("LEFT JOIN knowledge_tags t ON t.id = r.tag_id AND t.tenant_id = knowledges.tenant_id AND t.knowledge_base_id = knowledges.knowledge_base_id AND t.deleted_at IS NULL AND t.name IN ?", types.CandySelectableSubjects()).
			Where("knowledges.tenant_id = ? AND knowledges.knowledge_base_id = ? AND knowledges.parse_status = ?", tenant, selected, "completed").
			Order("knowledges.created_at DESC,knowledges.id,t.name").Scan(&rows).Error
		if err != nil {
			c.Status(503)
			return
		}
		titles := []string{}
		documents := []directoryItem{}
		var previous string
		for _, row := range rows {
			if len(documents) == 0 || previous != row.ID {
				previous = row.ID
				titles = append(titles, row.Title)
				documents = append(documents, directoryItem{Summary: row.Summary, SummaryStatus: row.SummaryStatus, ID: row.ID, Filename: row.Filename, Title: row.Title, Subjects: []string{}})
			}
			doc := &documents[len(documents)-1]
			if row.Subject != "" && !slices.Contains(doc.Subjects, row.Subject) {
				doc.Subjects = append(doc.Subjects, row.Subject)
			}
		}
		result["documents"] = documents
		result["titles"] = titles
	}
	c.JSON(200, result)
}
func (h *IntegrationAppsHandler) subscribeLibrary(c *gin.Context) {
	h.subscribeFrom(c, true)
}

// Read existing grants only. Membership, share and key scope must all still be active.
func (h *IntegrationAppsHandler) publisherShares(c *gin.Context) {
	target, ok := candyChildSpaceID(c)
	if !ok {
		return
	}
	db := h.db.WithContext(c.Request.Context())
	var dst types.CandyProvisioning
	var key types.TenantAPIKey
	if db.Where("integration_id = ? AND child_space_id = ? AND acknowledged = ?", c.GetString("provisioning_application_id"), target, true).Take(&dst).Error != nil ||
		db.Where("id = ? AND tenant_id = ? AND revoked_at IS NULL", dst.CredentialID, dst.TenantID).Take(&key).Error != nil {
		c.Status(404)
		return
	}
	var tenants []uint64
	for _, item := range c.MustGet("publishers").([]publisherItem) {
		tenants = append(tenants, item.ID)
	}
	if c.Query("details") != "1" {
		ids := []string{}
		err := db.Model(&types.KnowledgeBaseShare{}).
			Joins("JOIN organizations o ON o.id = kb_shares.organization_id AND o.deleted_at IS NULL AND o.owner_tenant_id = kb_shares.source_tenant_id").
			Joins("JOIN organization_tenant_members m ON m.organization_id = o.id AND m.tenant_id = ? AND m.role = 'viewer'", dst.TenantID).
			Where("kb_shares.permission = 'viewer' AND kb_shares.source_tenant_id IN ? AND kb_shares.knowledge_base_id IN ?", tenants, []string(key.KnowledgeBaseIDs)).
			Distinct().Pluck("kb_shares.knowledge_base_id", &ids).Error
		if err != nil {
			c.Status(503)
			return
		}
		c.JSON(200, gin.H{"knowledge_base_ids": ids})
		return
	}
	items := []struct {
		ID        string `json:"id"`
		Name      string `json:"name"`
		Publisher string `json:"publisher"`
	}{}
	err := publisherSubscriptions(db, c).
		Joins("JOIN knowledge_bases b ON b.id = kb_shares.knowledge_base_id AND b.tenant_id = kb_shares.source_tenant_id AND b.deleted_at IS NULL").
		Joins("JOIN tenants t ON t.id = b.tenant_id").
		Where("p.child_space_id = ? AND b.tenant_id IN ? AND (b.is_temporary = ? OR b.is_temporary IS NULL)", target, tenants, false).
		Distinct("b.id, b.name, t.name AS publisher").Order("publisher, b.name, b.id").Scan(&items).Error
	if err != nil {
		c.Status(503)
		return
	}
	ids := make([]string, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.ID)
	}
	c.JSON(200, gin.H{"knowledge_base_ids": ids, "subscriptions": items})
}

// Register an existing publisher library without changing any child grants.
func (h *IntegrationAppsHandler) registerPublisherLibrary(c *gin.Context) {
	db := h.db.WithContext(c.Request.Context())
	tenant, app, id := c.GetUint64("publisher"), c.GetString("provisioning_application_id"), c.Param("library")
	source := publisherLibraries(db, tenant).Select("id,tenant_id,? AS integration_id", app).Where("id = ?", id)
	if err := db.Exec("INSERT INTO candy_subscription_libraries (library_id,tenant_id,integration_id) ? ON CONFLICT (library_id) DO NOTHING", source).Error; err != nil {
		c.Status(503)
		return
	}
	var n int64
	if err := subscriptionCatalog(db, c).Where("l.library_id = ? AND l.tenant_id = ?", id, tenant).Count(&n).Error; err != nil {
		c.Status(503)
		return
	}
	if n != 1 {
		c.Status(404)
		return
	}
	c.JSON(200, gin.H{"id": id})
}
