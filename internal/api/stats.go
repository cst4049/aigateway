package api

import (
	"net/http"

	"org-portal/internal/service"

	"github.com/gin-gonic/gin"
)

func (a *App) handleMyUsage(c *gin.Context) {
	page, pageSize := pagination(c)
	views, total, err := a.llm.PersonalUsage(currentUser(c), c.Query("model"), c.Query("from"), c.Query("to"), page, pageSize)
	if err != nil {
		fail(c, err)
		return
	}
	respondList(c, views, total, page, pageSize)
}

func (a *App) handleOrgUsage(c *gin.Context) {
	orgID, ok := pathID(c, "orgId")
	if !ok {
		return
	}
	page, pageSize := pagination(c)
	views, total, err := a.llm.OrgUsage(currentUser(c).ID, orgID, c.Query("model"), c.Query("from"), c.Query("to"), page, pageSize)
	if err != nil {
		fail(c, err)
		return
	}
	respondList(c, views, total, page, pageSize)
}

func (a *App) handleOrgMemberUsage(c *gin.Context) {
	orgID, ok := pathID(c, "orgId")
	if !ok {
		return
	}
	page, pageSize := pagination(c)
	views, total, err := a.llm.OrgMemberUsage(currentUser(c).ID, orgID, c.Query("model"), c.Query("from"), c.Query("to"), page, pageSize)
	if err != nil {
		fail(c, err)
		return
	}
	respondList(c, views, total, page, pageSize)
}

func (a *App) handleAdminUsage(c *gin.Context) {
	page, pageSize := pagination(c)
	var orgID, userID int64
	if raw := c.Query("organization_id"); raw != "" {
		parsed, ok := parsePositiveInt(raw)
		if !ok {
			fail(c, errInvalidQuery)
			return
		}
		orgID = parsed
	}
	if raw := c.Query("user_id"); raw != "" {
		parsed, ok := parsePositiveInt(raw)
		if !ok {
			fail(c, errInvalidQuery)
			return
		}
		userID = parsed
	}
	views, total, err := a.llm.AdminUsage(currentUser(c), c.Query("model"), orgID, userID, c.Query("from"), c.Query("to"), page, pageSize)
	if err != nil {
		fail(c, err)
		return
	}
	respondList(c, views, total, page, pageSize)
}

// handleUsagePayload returns the input and output recorded on one call. The
// route is mounted for staff and for the personal call log; the service
// rechecks that the caller may read the row.
func (a *App) handleUsagePayload(c *gin.Context) {
	usageID, ok := pathID(c, "usageId")
	if !ok {
		return
	}
	view, err := a.llm.UsagePayload(currentUser(c), usageID)
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, view)
}

// handleMyUsageChain returns the routing chain of one of the caller's own
// personal-space calls; handleAdminUsageChain returns any call's chain.
func (a *App) handleMyUsageChain(c *gin.Context) {
	usageID, ok := pathID(c, "usageId")
	if !ok {
		return
	}
	view, err := a.llm.UsageRoutingChain(currentUser(c), usageID)
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, view)
}

func (a *App) handleMyOverview(c *gin.Context) {
	from, to := c.Query("from"), c.Query("to")
	_, hasFrom := c.GetQuery("from")
	_, hasTo := c.GetQuery("to")
	var (
		view *service.OverviewView
		err  error
	)
	if hasFrom || hasTo {
		view, err = a.llm.PersonalOverviewRange(currentUser(c), from, to, c.Query("granularity"))
	} else {
		view, err = a.llm.PersonalOverview(currentUser(c), c.Query("window"))
	}
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, view)
}

func (a *App) handleOrgOverview(c *gin.Context) {
	orgID, ok := pathID(c, "orgId")
	if !ok {
		return
	}
	from, to := c.Query("from"), c.Query("to")
	_, hasFrom := c.GetQuery("from")
	_, hasTo := c.GetQuery("to")
	var (
		view *service.OverviewView
		err  error
	)
	if hasFrom || hasTo {
		view, err = a.llm.OrgOverviewRange(currentUser(c).ID, orgID, from, to, c.Query("granularity"))
	} else {
		view, err = a.llm.OrgOverview(currentUser(c).ID, orgID, c.Query("window"))
	}
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, view)
}

func (a *App) handleOrgUsageOverview(c *gin.Context) {
	orgID, ok := pathID(c, "orgId")
	if !ok {
		return
	}
	view, err := a.llm.OrgUsageOverview(currentUser(c).ID, orgID, c.Query("window"))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, view)
}

func (a *App) handleOrgMemberOverview(c *gin.Context) {
	orgID, ok := pathID(c, "orgId")
	if !ok {
		return
	}
	from, to := c.Query("from"), c.Query("to")
	_, hasFrom := c.GetQuery("from")
	_, hasTo := c.GetQuery("to")
	var (
		view *service.OverviewView
		err  error
	)
	if hasFrom || hasTo {
		view, err = a.llm.OrgMemberOverviewRange(currentUser(c).ID, orgID, from, to, c.Query("granularity"))
	} else {
		view, err = a.llm.OrgMemberOverview(currentUser(c).ID, orgID, c.Query("window"))
	}
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, view)
}

func (a *App) handleAdminOverview(c *gin.Context) {
	from, to := c.Query("from"), c.Query("to")
	_, hasFrom := c.GetQuery("from")
	_, hasTo := c.GetQuery("to")
	var (
		view *service.OverviewView
		err  error
	)
	if hasFrom || hasTo {
		view, err = a.llm.AdminOverviewRange(currentUser(c), from, to, c.Query("granularity"))
	} else {
		view, err = a.llm.AdminOverview(currentUser(c), c.Query("window"))
	}
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, view)
}
