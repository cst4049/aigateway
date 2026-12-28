package api

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

func (a *App) handleAdminListUsers(c *gin.Context) {
	page, pageSize := pagination(c)
	views, total, err := a.admin.ListUsers(currentUser(c), c.Query("q"), c.Query("role"), page, pageSize)
	if err != nil {
		fail(c, err)
		return
	}
	respondList(c, views, total, page, pageSize)
}

func (a *App) handleAdminCreateUser(c *gin.Context) {
	var req struct {
		Username    string `json:"username"`
		DisplayName string `json:"display_name"`
		Email       string `json:"email"`
		Password    string `json:"password"`
		Role        string `json:"role"`
	}
	if !bindJSON(c, &req) {
		return
	}
	view, err := a.admin.CreateUser(currentUser(c), req.Username, req.DisplayName, req.Email, req.Password, req.Role, requestMeta(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusCreated, view)
}

func (a *App) handleAdminGetUser(c *gin.Context) {
	userID, ok := pathID(c, "userId")
	if !ok {
		return
	}
	view, memberships, err := a.admin.GetUser(currentUser(c), userID)
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, gin.H{"user": view, "memberships": memberships})
}

func (a *App) handleAdminSetUserStatus(c *gin.Context) {
	userID, ok := pathID(c, "userId")
	if !ok {
		return
	}
	var req struct {
		Status int `json:"status"`
	}
	if !bindJSON(c, &req) {
		return
	}
	if err := a.admin.SetUserStatus(currentUser(c), userID, req.Status, requestMeta(c)); err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, gin.H{"ok": true})
}

func (a *App) handleAdminSetUserRole(c *gin.Context) {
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
	if err := a.admin.SetUserRole(currentUser(c), userID, req.Role, requestMeta(c)); err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, gin.H{"ok": true})
}

func (a *App) handleAdminResetPassword(c *gin.Context) {
	userID, ok := pathID(c, "userId")
	if !ok {
		return
	}
	temporary, emailSent, err := a.admin.ResetPassword(currentUser(c), userID, requestMeta(c))
	if err != nil {
		fail(c, err)
		return
	}
	// The temporary password is shown to the administrator exactly once and
	// must not be cached by the browser or an intermediary.
	c.Header("Cache-Control", "no-store")
	respond(c, http.StatusOK, gin.H{"temporary_password": temporary, "email_sent": emailSent})
}

func (a *App) handleAdminListOrganizations(c *gin.Context) {
	page, pageSize := pagination(c)
	views, total, err := a.admin.ListOrganizations(currentUser(c), c.Query("q"), c.Query("status"), page, pageSize)
	if err != nil {
		fail(c, err)
		return
	}
	respondList(c, views, total, page, pageSize)
}

func (a *App) handleAdminCreateOrganization(c *gin.Context) {
	var req struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		OwnerUserID int64  `json:"owner_user_id"`
	}
	if !bindJSON(c, &req) {
		return
	}
	view, err := a.admin.CreateOrganization(currentUser(c), req.Name, req.Description, req.OwnerUserID, requestMeta(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusCreated, view)
}

func (a *App) handleAdminSetOrgStatus(c *gin.Context) {
	orgID, ok := pathID(c, "orgId")
	if !ok {
		return
	}
	var req struct {
		Status string `json:"status"`
	}
	if !bindJSON(c, &req) {
		return
	}
	if err := a.admin.SetOrganizationStatus(currentUser(c), orgID, req.Status, requestMeta(c)); err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, gin.H{"ok": true})
}

func (a *App) handleAdminAddMember(c *gin.Context) {
	orgID, ok := pathID(c, "orgId")
	if !ok {
		return
	}
	var req struct {
		UserID int64  `json:"user_id"`
		Role   string `json:"role"`
		UnitID *int64 `json:"unit_id"`
	}
	if !bindJSON(c, &req) {
		return
	}
	if err := a.admin.AddMember(currentUser(c), orgID, req.UserID, req.Role, req.UnitID, requestMeta(c)); err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, gin.H{"ok": true})
}

func (a *App) handleAdminTransferOwner(c *gin.Context) {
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
	if err := a.admin.TransferOwner(currentUser(c), orgID, req.UserID, requestMeta(c)); err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, gin.H{"ok": true})
}

func (a *App) handleAdminListApplications(c *gin.Context) {
	page, pageSize := pagination(c)
	views, total, err := a.applications.ListForReview(currentUser(c), c.DefaultQuery("status", "pending"), page, pageSize)
	if err != nil {
		fail(c, err)
		return
	}
	respondList(c, views, total, page, pageSize)
}

func (a *App) handleAdminReviewApplication(c *gin.Context) {
	applicationID, ok := pathID(c, "applicationId")
	if !ok {
		return
	}
	var req struct {
		Approve bool   `json:"approve"`
		Note    string `json:"note"`
	}
	if !bindJSON(c, &req) {
		return
	}
	view, err := a.applications.Review(currentUser(c), applicationID, req.Approve, req.Note, requestMeta(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, view)
}

func (a *App) handleAdminListAudit(c *gin.Context) {
	page, pageSize := pagination(c)
	var orgID *int64
	if raw := c.Query("organization_id"); raw != "" {
		parsed, ok := parsePositiveInt(raw)
		if !ok {
			fail(c, errInvalidQuery)
			return
		}
		orgID = &parsed
	}
	views, total, err := a.admin.ListAudit(currentUser(c), orgID, c.Query("q"), page, pageSize)
	if err != nil {
		fail(c, err)
		return
	}
	respondList(c, views, total, page, pageSize)
}
