package handler

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type integrationApp struct {
	ID          string `json:"id" gorm:"size:36;primaryKey"`
	Name        string `json:"name" gorm:"size:128;not null"`
	Environment string `json:"environment" gorm:"size:16;not null"`
	Enabled     bool   `json:"enabled" gorm:"not null"`
}

type integrationCredential struct {
	ID            string     `json:"id" gorm:"size:36;primaryKey"`
	ApplicationID string     `json:"application_id" gorm:"size:36;index;not null"`
	TokenHash     string     `json:"-" gorm:"size:64;uniqueIndex;not null"`
	CreatedAt     time.Time  `json:"created_at"`
	RevokedAt     *time.Time `json:"revoked_at"`
}

type IntegrationAppsHandler struct {
	db          *gorm.DB
	provisioner CandyProvisioner
}

func NewIntegrationAppsHandler(db *gorm.DB, provisioner CandyProvisioner) *IntegrationAppsHandler {
	return &IntegrationAppsHandler{db: db, provisioner: provisioner}
}

func (h *IntegrationAppsHandler) RegisterProvisioning(routes *gin.RouterGroup) {
	if h == nil {
		return
	}
	group := routes.Group("/integrations/spaces", h.authenticate)
	publishers := routes.Group("/integrations/publishers", h.authenticate, h.publisherAccess)
	publishers.GET("", h.publisherCatalog)
	publishers.GET("/children/:child_space_id", h.publisherShares)
	publishers.POST("", h.createPublisherResource)
	publishers.POST("/:publisher/libraries", h.createPublisherResource)
	publishers.PUT("/:publisher/libraries/:library/register", h.registerPublisherLibrary)
	publishers.GET("/subscribable", h.subscribableLibraries)
	group.PUT("/:child_space_id/publisher-subscriptions/:library", h.publisherAccess, h.subscribeLibrary)
	provisioning := &CandyProvisioningHandler{provisioner: h.provisioner}
	group.PUT("/:child_space_id", provisioning.provision)
	group.POST("/:child_space_id/ack", provisioning.acknowledge)
	group.PUT("/:child_space_id/public-subscription", h.publicSubscription)
	group.GET("/:child_space_id/public-libraries", h.listPublicLibraries)
	group.PUT("/:child_space_id/members/:member_id", h.syncMember)
	group.DELETE("/:child_space_id/members/:member_id", h.syncMember)
}

func integrationTokenHash(token string) string {
	digest := sha256.Sum256([]byte(token))
	return hex.EncodeToString(digest[:])
}

func (h *IntegrationAppsHandler) authenticate(c *gin.Context) {
	token, ok := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer ")
	if !ok || !strings.HasPrefix(token, "wkapp_") || len(token) != 70 {
		c.AbortWithStatus(http.StatusUnauthorized)
		return
	}
	var key integrationCredential
	err := h.db.WithContext(c.Request.Context()).Model(&integrationCredential{}).
		Joins("JOIN integration_apps ON integration_apps.id = integration_credentials.application_id").
		Where("integration_credentials.token_hash = ? AND integration_credentials.revoked_at IS NULL AND integration_apps.enabled = ?", integrationTokenHash(token), true).
		Take(&key).Error
	if err != nil {
		c.AbortWithStatus(http.StatusUnauthorized)
		return
	}
	c.Set("provisioning_application_id", key.ApplicationID)
	c.Next()
}

func (h *IntegrationAppsHandler) RegisterAdmin(routes *gin.RouterGroup) {
	if h == nil {
		return
	}
	routes.GET("/integration-apps", h.list)
	routes.POST("/integration-apps", h.create)
	routes.GET("/integration-apps/:id/credentials", h.listCredentials)
	routes.POST("/integration-apps/:id/credentials", h.issue)
	routes.DELETE("/integration-apps/:id/credentials/:credential", h.revoke)
}

func (h *IntegrationAppsHandler) list(c *gin.Context) {
	apps := []integrationApp{}
	if h.db.WithContext(c.Request.Context()).Order("name, id").Find(&apps).Error != nil {
		c.Status(http.StatusServiceUnavailable)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": apps})
}

func (h *IntegrationAppsHandler) create(c *gin.Context) {
	var request struct {
		Name        string `json:"name" binding:"required,max=128"`
		Environment string `json:"environment" binding:"required,oneof=test production"`
	}
	if c.ShouldBindJSON(&request) != nil || strings.TrimSpace(request.Name) == "" {
		c.Status(http.StatusBadRequest)
		return
	}
	app := integrationApp{ID: uuid.NewString(), Name: strings.TrimSpace(request.Name), Environment: request.Environment, Enabled: true}
	if h.db.WithContext(c.Request.Context()).Create(&app).Error != nil {
		c.Status(http.StatusServiceUnavailable)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"success": true, "data": app})
}

func (h *IntegrationAppsHandler) listCredentials(c *gin.Context) {
	keys := []integrationCredential{}
	if h.db.WithContext(c.Request.Context()).Select("id", "application_id", "created_at", "revoked_at").
		Where("application_id = ?", c.Param("id")).Order("created_at DESC").Find(&keys).Error != nil {
		c.Status(http.StatusServiceUnavailable)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": keys})
}

func (h *IntegrationAppsHandler) issue(c *gin.Context) {
	db := h.db.WithContext(c.Request.Context())
	var app integrationApp
	if db.Where("id = ? AND enabled = ?", c.Param("id"), true).Take(&app).Error != nil {
		c.Status(http.StatusNotFound)
		return
	}
	var entropy [32]byte
	if _, err := rand.Read(entropy[:]); err != nil {
		c.Status(http.StatusServiceUnavailable)
		return
	}
	token := "wkapp_" + hex.EncodeToString(entropy[:])
	key := integrationCredential{ID: uuid.NewString(), ApplicationID: app.ID, TokenHash: integrationTokenHash(token)}
	if db.Create(&key).Error != nil {
		c.Status(http.StatusServiceUnavailable)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusCreated, gin.H{"success": true, "data": gin.H{"id": key.ID, "token": token}})
}

func (h *IntegrationAppsHandler) revoke(c *gin.Context) {
	result := h.db.WithContext(c.Request.Context()).Model(&integrationCredential{}).
		Where("id = ? AND application_id = ? AND revoked_at IS NULL", c.Param("credential"), c.Param("id")).
		Update("revoked_at", time.Now().UTC())
	if result.Error != nil {
		c.Status(http.StatusServiceUnavailable)
		return
	}
	c.Status(http.StatusNoContent)
}
