package api

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// --- Platform traffic control --------------------------------------------

// handleAdminTraffic lists tenants and personal users with their stored and
// effective limits.
func (a *App) handleAdminTraffic(c *gin.Context) {
	view, err := a.llm.AdminTraffic(currentUser(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, view)
}

// handleAdminTrafficOptions lists every tenant for the add dialog. The list
// itself only returns tenants that already have a record.
func (a *App) handleAdminTrafficOptions(c *gin.Context) {
	options, err := a.llm.TenantTrafficOptions(currentUser(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, options)
}

// handleAdminUserTrafficOptions lists regular accounts that can receive a
// personal traffic limit, including organization members.
func (a *App) handleAdminUserTrafficOptions(c *gin.Context) {
	options, err := a.llm.UserTrafficOptions(currentUser(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, options)
}

type trafficLimitRequest struct {
	// Null clears the override so the level above applies; an explicit zero
	// blocks calls.
	RPM *int `json:"rpm"`
	TPM *int `json:"tpm"`
}

// handleSetTenantTraffic updates one tenant limit. Null clears the override so
// the global tenant default applies.
func (a *App) handleSetTenantTraffic(c *gin.Context) {
	orgID, ok := pathID(c, "orgId")
	if !ok {
		return
	}
	var req trafficLimitRequest
	if !bindJSON(c, &req) {
		return
	}
	view, err := a.llm.SetTenantTraffic(currentUser(c), orgID, req.RPM, req.TPM, requestMeta(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, view)
}

// handleSetUserTraffic updates one personal account limit. Null clears the
// override so the global personal default applies.
func (a *App) handleSetUserTraffic(c *gin.Context) {
	userID, ok := pathID(c, "userId")
	if !ok {
		return
	}
	var req trafficLimitRequest
	if !bindJSON(c, &req) {
		return
	}
	view, err := a.llm.SetUserTraffic(currentUser(c), userID, req.RPM, req.TPM, requestMeta(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, view)
}

// --- Tenant traffic control ----------------------------------------------

// handleOrgTraffic lists a tenant's members with their stored and effective
// limits.
func (a *App) handleOrgTraffic(c *gin.Context) {
	orgID, ok := pathID(c, "orgId")
	if !ok {
		return
	}
	view, err := a.llm.OrgTraffic(currentUser(c).ID, orgID)
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, view)
}

// handleSetMemberTraffic updates one member limit. Zero clears the override so
// the tenant limit applies.
func (a *App) handleSetMemberTraffic(c *gin.Context) {
	orgID, ok := pathID(c, "orgId")
	if !ok {
		return
	}
	userID, ok := pathID(c, "userId")
	if !ok {
		return
	}
	var req trafficLimitRequest
	if !bindJSON(c, &req) {
		return
	}
	view, err := a.llm.SetMemberTraffic(currentUser(c), orgID, userID, req.RPM, req.TPM, requestMeta(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, view)
}
