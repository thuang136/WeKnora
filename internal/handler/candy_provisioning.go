package handler

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type CandyProvisioner interface {
	Provision(ctx context.Context, integrationID, childSpaceID string, subjects ...string) (types.CandyProvisioningResult, error)
	Acknowledge(ctx context.Context, integrationID, childSpaceID string, credentialID uint64) error
}

type CandyProvisioningHandler struct {
	provisioner CandyProvisioner
	identity    string
	tokenHash   [32]byte
}

func NewCandyProvisioningHandler(provisioner CandyProvisioner, identity, token string) *CandyProvisioningHandler {
	if provisioner == nil || identity == "" || len(identity) > 64 || len(token) < 32 {
		return nil
	}
	return &CandyProvisioningHandler{provisioner: provisioner, identity: identity, tokenHash: sha256.Sum256([]byte(token))}
}

func (h *CandyProvisioningHandler) Register(routes *gin.RouterGroup) {
	if h == nil {
		return
	}
	group := routes.Group("/integrations/candy/child-spaces", h.authorize)
	group.PUT("/:child_space_id", h.provision)
	group.POST("/:child_space_id/ack", h.acknowledge)
}

func (h *CandyProvisioningHandler) authorize(c *gin.Context) {
	token, ok := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer ")
	hash := sha256.Sum256([]byte(token))
	if !ok || subtle.ConstantTimeCompare(hash[:], h.tokenHash[:]) != 1 {
		c.AbortWithStatus(http.StatusUnauthorized)
		return
	}
	c.Set("provisioning_application_id", h.identity)
	c.Next()
}

func candyChildSpaceID(c *gin.Context) (string, bool) {
	raw := c.Param("child_space_id")
	id, err := uuid.Parse(raw)
	if err != nil || id == uuid.Nil || id.String() != raw {
		c.Status(http.StatusBadRequest)
		return "", false
	}
	return raw, true
}

func (h *CandyProvisioningHandler) provision(c *gin.Context) {
	id, ok := candyChildSpaceID(c)
	if !ok {
		return
	}
	var request struct {
		Subjects []string `json:"subjects"`
	}
	if err := c.ShouldBindJSON(&request); err != nil && !errors.Is(err, io.EOF) {
		c.Status(http.StatusBadRequest)
		return
	}
	allowed := types.CandySelectableSubjects()
	if request.Subjects != nil && (len(request.Subjects) == 0 || len(request.Subjects) > len(allowed)) {
		c.Status(http.StatusBadRequest)
		return
	}
	for i, subject := range request.Subjects {
		if !slices.Contains(allowed, subject) || slices.Contains(request.Subjects[:i], subject) {
			c.Status(http.StatusBadRequest)
			return
		}
	}
	result, err := h.provisioner.Provision(c.Request.Context(), c.GetString("provisioning_application_id"), id, request.Subjects...)
	switch {
	case errors.Is(err, types.ErrIntegrationModelsRequired):
		c.JSON(http.StatusConflict, gin.H{"code": "integration_models_required"})
	case errors.Is(err, types.ErrCandyProvisionPending):
		c.Header("Retry-After", "2")
		c.Status(http.StatusAccepted)
	case err != nil:
		c.Status(http.StatusServiceUnavailable)
	default:
		c.Header("Cache-Control", "no-store")
		c.JSON(http.StatusOK, result)
	}
}

func (h *CandyProvisioningHandler) acknowledge(c *gin.Context) {
	id, ok := candyChildSpaceID(c)
	if !ok {
		return
	}
	var request struct {
		CredentialID string `json:"credential_id" binding:"required"`
	}
	if err := c.ShouldBindJSON(&request); err != nil {
		c.Status(http.StatusBadRequest)
		return
	}
	keyID, err := strconv.ParseUint(request.CredentialID, 10, 64)
	if err != nil || keyID == 0 {
		c.Status(http.StatusBadRequest)
		return
	}
	err = h.provisioner.Acknowledge(c.Request.Context(), c.GetString("provisioning_application_id"), id, keyID)
	switch {
	case errors.Is(err, types.ErrCandyCredentialMismatch):
		c.Status(http.StatusConflict)
	case err != nil:
		c.Status(http.StatusServiceUnavailable)
	default:
		c.Status(http.StatusNoContent)
	}
}
