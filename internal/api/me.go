package api

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

func (a *App) handleMyOrganizations(c *gin.Context) {
	views, err := a.auth.Memberships(currentUser(c).ID)
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, views)
}

func (a *App) handleMyApplications(c *gin.Context) {
	views, err := a.applications.ListMine(currentUser(c).ID)
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, views)
}

func (a *App) handleCreateApplication(c *gin.Context) {
	var req struct {
		ProposedName string `json:"proposed_name"`
		Description  string `json:"description"`
	}
	if !bindJSON(c, &req) {
		return
	}
	view, err := a.applications.Create(currentUser(c), req.ProposedName, req.Description, requestMeta(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusCreated, view)
}

func (a *App) handleCancelApplication(c *gin.Context) {
	applicationID, ok := pathID(c, "applicationId")
	if !ok {
		return
	}
	if err := a.applications.Cancel(currentUser(c), applicationID, requestMeta(c)); err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, gin.H{"ok": true})
}

func (a *App) handleJoinOrganization(c *gin.Context) {
	var req struct {
		Code string `json:"code"`
	}
	if !bindJSON(c, &req) {
		return
	}
	view, err := a.orgs.JoinByCode(currentUser(c), req.Code, requestMeta(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, view)
}
