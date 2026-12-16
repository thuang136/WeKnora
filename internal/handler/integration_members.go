package handler

import (
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"net/http"
	"time"
)

func (h *IntegrationAppsHandler) syncMember(c *gin.Context) {
	space, ok := candyChildSpaceID(c)
	if !ok {
		return
	}
	member, err := uuid.Parse(c.Param("member_id"))
	if err != nil || member == uuid.Nil {
		c.Status(400)
		return
	}
	app := c.GetString("provisioning_application_id")
	id := uuid.NewSHA1(uuid.NameSpaceURL, []byte("candy/member/"+app+"/"+space+"/"+member.String())).String()
	err = h.db.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		var binding types.CandyProvisioning
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("integration_id = ? AND child_space_id = ? AND tenant_id > 0 AND knowledge_base_id <> ?", app, space, "").Take(&binding).Error; err != nil {
			return err
		}
		tenant := binding.TenantID
		if c.Request.Method == http.MethodDelete {
			return tx.Where("tenant_id = ? AND user_id = ?", tenant, id).Delete(&types.TenantMember{}).Error
		}
		// Synthetic identity scoped to this app and space. No interactive password.
		name := "family-" + id
		user := types.User{ID: id, Username: name, Email: name + "@candy.invalid", PasswordHash: "!", TenantID: tenant, IsActive: true}
		if err := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "id"}}, DoNothing: true}).Create(&user).Error; err != nil {
			return err
		}
		m := types.TenantMember{TenantID: tenant, UserID: id}
		return tx.Where("tenant_id = ? AND user_id = ?", tenant, id).Assign(map[string]any{"role": types.TenantRoleContributor, "status": "active"}).Attrs(types.TenantMember{JoinedAt: time.Now()}).FirstOrCreate(&m).Error
	})
	if err == gorm.ErrRecordNotFound {
		c.Status(404)
		return
	}
	if err != nil {
		c.Status(503)
		return
	}
	c.Status(204)
}
