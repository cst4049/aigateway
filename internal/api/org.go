package api

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

func (a *App) handleOrgView(c *gin.Context) {
	orgID, ok := pathID(c, "orgId")
	if !ok {
		return
	}
	view, err := a.orgs.View(currentUser(c).ID, orgID)
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, view)
}

func (a *App) handleUpdateOrganization(c *gin.Context) {
	orgID, ok := pathID(c, "orgId")
	if !ok {
		return
	}
	var req struct {
		Name                   string `json:"name"`
		Description            string `json:"description"`
		UnitAdminManageSubtree *bool  `json:"unit_admin_manage_subtree"`
	}
	if !bindJSON(c, &req) {
		return
	}
	view, err := a.orgs.UpdateOrg(currentUser(c), orgID, req.Name, req.Description, req.UnitAdminManageSubtree, requestMeta(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, view)
}

func (a *App) handleListMembers(c *gin.Context) {
	orgID, ok := pathID(c, "orgId")
	if !ok {
		return
	}
	views, err := a.orgs.ListMembers(currentUser(c).ID, orgID)
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, views)
}

func (a *App) handleSetMemberRole(c *gin.Context) {
	orgID, ok := pathID(c, "orgId")
	if !ok {
		return
	}
	userID, ok := pathID(c, "userId")
	if !ok {
		return
	}
	var req struct {
		Role string `json:"role"`
	}
	if !bindJSON(c, &req) {
		return
	}
	if err := a.orgs.SetMemberRole(currentUser(c), orgID, userID, req.Role, requestMeta(c)); err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, gin.H{"ok": true})
}

func (a *App) handleSetMemberUnit(c *gin.Context) {
	orgID, ok := pathID(c, "orgId")
	if !ok {
		return
	}
	userID, ok := pathID(c, "userId")
	if !ok {
		return
	}
	var req struct {
		UnitID *int64 `json:"unit_id"`
	}
	if !bindJSON(c, &req) {
		return
	}
	if err := a.orgs.SetMemberUnit(currentUser(c), orgID, userID, req.UnitID, requestMeta(c)); err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, gin.H{"ok": true})
}

func (a *App) handleRemoveMember(c *gin.Context) {
	orgID, ok := pathID(c, "orgId")
	if !ok {
		return
	}
	userID, ok := pathID(c, "userId")
	if !ok {
		return
	}
	if err := a.orgs.RemoveMember(currentUser(c), orgID, userID, requestMeta(c)); err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, gin.H{"ok": true})
}

func (a *App) handleLeaveOrganization(c *gin.Context) {
	orgID, ok := pathID(c, "orgId")
	if !ok {
		return
	}
	if err := a.orgs.Leave(currentUser(c), orgID, requestMeta(c)); err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, gin.H{"ok": true})
}

func (a *App) handleTransferOwner(c *gin.Context) {
	orgID, ok := pathID(c, "orgId")
	if !ok {
		return
	}
	var req struct {
		UserID int64 `json:"user_id"`
	}
	if !bindJSON(c, &req) {
		return
	}
	if err := a.orgs.TransferOwner(currentUser(c), orgID, req.UserID, requestMeta(c)); err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, gin.H{"ok": true})
}

func (a *App) handleListUnits(c *gin.Context) {
	orgID, ok := pathID(c, "orgId")
	if !ok {
		return
	}
	views, err := a.orgs.ListUnits(currentUser(c).ID, orgID)
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, views)
}

func (a *App) handleCreateUnit(c *gin.Context) {
	orgID, ok := pathID(c, "orgId")
	if !ok {
		return
	}
	var req struct {
		ParentID int64  `json:"parent_id"`
		Name     string `json:"name"`
	}
	if !bindJSON(c, &req) {
		return
	}
	view, err := a.orgs.CreateUnit(currentUser(c), orgID, req.ParentID, req.Name, requestMeta(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusCreated, view)
}

func (a *App) handleRenameUnit(c *gin.Context) {
	orgID, ok := pathID(c, "orgId")
	if !ok {
		return
	}
	unitID, ok := pathID(c, "unitId")
	if !ok {
		return
	}
	var req struct {
		Name string `json:"name"`
	}
	if !bindJSON(c, &req) {
		return
	}
	view, err := a.orgs.RenameUnit(currentUser(c), orgID, unitID, req.Name, requestMeta(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, view)
}

func (a *App) handleDeleteUnit(c *gin.Context) {
	orgID, ok := pathID(c, "orgId")
	if !ok {
		return
	}
	unitID, ok := pathID(c, "unitId")
	if !ok {
		return
	}
	if err := a.orgs.DeleteUnit(currentUser(c), orgID, unitID, requestMeta(c)); err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, gin.H{"ok": true})
}

func (a *App) handleListInvites(c *gin.Context) {
	orgID, ok := pathID(c, "orgId")
	if !ok {
		return
	}
	views, err := a.orgs.ListInvites(currentUser(c).ID, orgID)
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, views)
}

func (a *App) handleCreateInvite(c *gin.Context) {
	orgID, ok := pathID(c, "orgId")
	if !ok {
		return
	}
	var req struct {
		UnitID       *int64 `json:"unit_id"`
		MaxUses      int    `json:"max_uses"`
		ExpiresHours int    `json:"expires_hours"`
	}
	if !bindJSON(c, &req) {
		return
	}
	view, code, err := a.orgs.CreateInvite(currentUser(c), orgID, req.UnitID, req.MaxUses, req.ExpiresHours, requestMeta(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusCreated, gin.H{"invite": view, "code": code})
}

func (a *App) handleRevokeInvite(c *gin.Context) {
	orgID, ok := pathID(c, "orgId")
	if !ok {
		return
	}
	inviteID, ok := pathID(c, "inviteId")
	if !ok {
		return
	}
	if err := a.orgs.RevokeInvite(currentUser(c), orgID, inviteID, requestMeta(c)); err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, gin.H{"ok": true})
}
