package handler

import (
	"errors"
	"net/http"
	"os"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// The publisher is operator-selected. Never accept an arbitrary source from a client.
func (h *IntegrationAppsHandler) publicSubscription(c *gin.Context) {
	target, ok := candyChildSpaceID(c)
	if !ok {
		return
	}
	source := os.Getenv("CANDY_PUBLIC_SPACE_ID")
	app := c.GetString("provisioning_application_id")
	if source == "" || source == target || app == "" {
		c.Status(404)
		return
	}
	var kb string
	err := h.db.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		var src, dst types.CandyProvisioning
		lookup := func(id string) *gorm.DB {
			return tx.Where("integration_id = ? AND child_space_id = ? AND acknowledged = ? AND tenant_id > 0 AND knowledge_base_id <> ?", app, id, true, "")
		}
		if err := lookup(source).Take(&src).Error; err != nil {
			return err
		}
		if err := lookup(target).Clauses(clause.Locking{Strength: "UPDATE"}).Take(&dst).Error; err != nil {
			return err
		}
		if src.TenantID == dst.TenantID {
			return gorm.ErrRecordNotFound
		}
		kb = src.KnowledgeBaseID
		var key types.TenantAPIKey
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND tenant_id = ? AND revoked_at IS NULL", dst.CredentialID, dst.TenantID).Take(&key).Error; err != nil {
			return err
		}
		orgID := uuid.NewSHA1(uuid.NameSpaceURL, []byte("candy/subscription/"+app+"/"+source+"/"+target)).String()
		var org types.Organization
		err := tx.Unscoped().Select("id", "owner_tenant_id", "deleted_at").Where("id = ?", orgID).Take(&org).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			owner := uuid.NewSHA1(uuid.NameSpaceURL, []byte("candy/publisher/"+app+"/"+source)).String()
			name := "publisher-" + owner
			user := types.User{ID: owner, TenantID: src.TenantID, Username: name, Email: name + "@candy.invalid", PasswordHash: "!", IsActive: true}
			if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&user).Error; err != nil {
				return err
			}
			now := time.Now()
			org = types.Organization{ID: orgID, Name: "学霸空间", OwnerID: owner, OwnerTenantID: src.TenantID, InviteCode: uuid.NewString()[:30], InviteCodeExpiresAt: &now, MemberLimit: 2, RequireApproval: true}
			if err := tx.Create(&org).Error; err != nil {
				return err
			}
			members := []types.OrganizationTenantMember{
				{ID: uuid.NewString(), OrganizationID: orgID, TenantID: src.TenantID, Role: types.OrgRoleAdmin, RepresentativeUserID: owner, JoinedAt: &now},
				{ID: uuid.NewString(), OrganizationID: orgID, TenantID: dst.TenantID, Role: types.OrgRoleViewer, JoinedAt: &now},
			}
			if err := tx.Create(&members).Error; err != nil {
				return err
			}
			share := types.KnowledgeBaseShare{ID: uuid.NewString(), KnowledgeBaseID: kb, SourceTenantID: src.TenantID, OrganizationID: orgID, Permission: types.OrgRoleViewer, SharedByUserID: owner}
			if err := tx.Create(&share).Error; err != nil {
				return err
			}
			key.KnowledgeBaseIDs = append(key.KnowledgeBaseIDs, kb)
			return tx.Model(&key).Update("knowledge_base_ids", key.KnowledgeBaseIDs).Error
		}
		if err != nil {
			return err
		}
		if org.DeletedAt.Valid || org.OwnerTenantID != src.TenantID {
			return gorm.ErrRecordNotFound
		}
		// Never re-add a member or share that was explicitly revoked.
		return tx.Where("organization_id = ? AND knowledge_base_id = ? AND source_tenant_id = ? AND permission = ?", orgID, kb, src.TenantID, types.OrgRoleViewer).
			Where("EXISTS (SELECT 1 FROM organization_tenant_members WHERE organization_id = ? AND tenant_id = ? AND role = 'viewer')", orgID, dst.TenantID).Take(&types.KnowledgeBaseShare{}).Error
	})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		c.Status(404)
		return
	}
	if err != nil {
		c.Status(503)
		return
	}
	c.JSON(http.StatusOK, gin.H{"knowledge_base_ids": []string{kb}})
}
