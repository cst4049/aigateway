package api

import (
	"net/http"

	"org-portal/internal/service"

	"github.com/gin-gonic/gin"
)

func (a *App) handleMyAlertRules(c *gin.Context) {
	rules, err := a.alerts.ListRules(currentUser(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, rules)
}

func (a *App) handleSaveMyAlertRule(c *gin.Context) {
	var req service.AlertRuleInput
	if !bindJSON(c, &req) {
		return
	}
	rule, err := a.alerts.SaveRule(currentUser(c), req)
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, rule)
}

func (a *App) handleUpdateMyAlertRule(c *gin.Context) {
	ruleID, ok := pathID(c, "ruleId")
	if !ok {
		return
	}
	var req service.AlertRuleUpdate
	if !bindJSON(c, &req) {
		return
	}
	rule, err := a.alerts.UpdateRule(currentUser(c), ruleID, req)
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, rule)
}

func (a *App) handleDeleteMyAlertRule(c *gin.Context) {
	ruleID, ok := pathID(c, "ruleId")
	if !ok {
		return
	}
	if err := a.alerts.DeleteRule(currentUser(c), ruleID); err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, gin.H{"ok": true})
}

func (a *App) handleMyAlerts(c *gin.Context) {
	page, pageSize := pagination(c)
	views, total, err := a.alerts.ListAlerts(currentUser(c).ID, page, pageSize)
	if err != nil {
		fail(c, err)
		return
	}
	respondList(c, views, total, page, pageSize)
}

func (a *App) handleMyAlertUnreadCount(c *gin.Context) {
	count, err := a.alerts.UnreadCount(currentUser(c).ID)
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, gin.H{"count": count})
}

func (a *App) handleMarkMyAlertsRead(c *gin.Context) {
	count, err := a.alerts.MarkAllRead(currentUser(c).ID)
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, gin.H{"updated": count})
}

func (a *App) handleMarkMyAlertRead(c *gin.Context) {
	alertID, ok := pathID(c, "alertId")
	if !ok {
		return
	}
	if err := a.alerts.MarkRead(currentUser(c).ID, alertID); err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, gin.H{"ok": true})
}

func (a *App) handleDeleteMyAlert(c *gin.Context) {
	alertID, ok := pathID(c, "alertId")
	if !ok {
		return
	}
	if err := a.alerts.DeleteAlert(currentUser(c).ID, alertID); err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, gin.H{"ok": true})
}
