package handler

import (
	"errors"
	"net/http"
	"os"
	"slices"
	"strconv"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// The publisher is operator-selected. Never accept an arbitrary source from a client.
func (h *IntegrationAppsHandler) publicSubscription(c *gin.Context) {
	h.subscribeFrom(c, false)
}
func (h *IntegrationAppsHandler) subscribeFrom(c *gin.Context, managed bool) {
	target, ok := candyChildSpaceID(c)
	if !ok {
		return
	}
	source := os.Getenv("CANDY_PUBLIC_SPACE_ID")
	app := c.GetString("provisioning_application_id")
	if _, err := uuid.Parse(source); err != nil {
		c.Status(404)
		return
	}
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
		if managed {
			kb = c.Param("library")
			var library types.KnowledgeBase
			if err := subscriptionCatalog(tx, c).Where("knowledge_bases.id = ?", kb).Take(&library).Error; err != nil {
				return err
			}
			if library.TenantID == dst.TenantID {
				return gorm.ErrRecordNotFound
			}
			if library.TenantID != src.TenantID {
				source = "publisher-" + strconv.FormatUint(library.TenantID, 10)
				src.TenantID = library.TenantID
				src.KnowledgeBaseID = ""
			}
		} else {
			kb = src.KnowledgeBaseID
			if selected := c.Query("library"); selected != "" {
				var library types.KnowledgeBase
				q, err := publicLibraryQuery(tx, src)
				if err != nil {
					return err
				}
				if err := q.Where("id = ?", selected).Take(&library).Error; err != nil {
					return err
				}
				kb = library.ID
			}
		}
		var key types.TenantAPIKey
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND tenant_id = ? AND revoked_at IS NULL", dst.CredentialID, dst.TenantID).Take(&key).Error; err != nil {
			return err
		}
		orgKey := "candy/subscription/" + app + "/" + source + "/" + target
		if kb != src.KnowledgeBaseID {
			orgKey += "/" + kb
		}
		orgID := uuid.NewSHA1(uuid.NameSpaceURL, []byte(orgKey)).String()
		var org types.Organization
		err := tx.Unscoped().Select("id", "owner_tenant_id", "deleted_at").Where("id = ?", orgID).Take(&org).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			if c.Query("existing") == "1" {
				return err
			}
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
			if !slices.Contains(key.KnowledgeBaseIDs, kb) {
				key.KnowledgeBaseIDs = append(key.KnowledgeBaseIDs, kb)
			}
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

func publicLibraryQuery(tx *gorm.DB, src types.CandyProvisioning) (*gorm.DB, error) {
	var key types.TenantAPIKey
	if err := tx.Where("id = ? AND tenant_id = ? AND revoked_at IS NULL", src.CredentialID, src.TenantID).Take(&key).Error; err != nil {
		return nil, err
	}
	return tx.Model(&types.KnowledgeBase{}).Where("tenant_id = ? AND id IN ? AND (is_temporary = ? OR is_temporary IS NULL)", src.TenantID, []string(key.KnowledgeBaseIDs), false), nil
}

func (h *IntegrationAppsHandler) listPublicLibraries(c *gin.Context) {
	source, ok := candyChildSpaceID(c)
	if !ok {
		return
	}
	app := c.GetString("provisioning_application_id")
	if source != os.Getenv("CANDY_PUBLIC_SPACE_ID") || app == "" {
		c.Status(404)
		return
	}
	db := h.db.WithContext(c.Request.Context())
	var src types.CandyProvisioning
	if err := db.Where("integration_id = ? AND child_space_id = ? AND acknowledged = ? AND tenant_id > 0", app, source, true).Take(&src).Error; err != nil {
		c.Status(404)
		return
	}
	q, err := publicLibraryQuery(db, src)
	if err != nil {
		c.Status(503)
		return
	}
	type libraryItem struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	items := make([]libraryItem, 0)
	if err := q.Select("id", "name").Order("created_at ASC, id ASC").Find(&items).Error; err != nil {
		c.Status(503)
		return
	}
	c.JSON(200, gin.H{"items": items})
}
