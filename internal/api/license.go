package api

import (
	"net/http"
	"strconv"
	"time"

	"org-portal/internal/service"

	"github.com/gin-gonic/gin"
)

func (a *App) handleGetLicense(c *gin.Context) {
	user := currentUser(c)
	if user == nil || !user.IsAdmin() {
		fail(c, service.ErrForbidden)
		return
	}
	respond(c, http.StatusOK, a.license.Status())
}

func (a *App) handleImportLicense(c *gin.Context) {
	user := currentUser(c)
	if user == nil || !user.IsAdmin() {
		fail(c, service.ErrForbidden)
		return
	}
	if !a.limiter.Allow("license-import:"+strconv.FormatInt(user.ID, 10), 20, 10*time.Minute) {
		fail(c, service.ErrRateLimited)
		return
	}
	var req struct {
		License string `json:"license"`
	}
	if !bindJSON(c, &req) {
		return
	}
	status, err := a.license.Import(user, req.License, requestMeta(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, status)
}

func (a *App) handleIssueLicense(c *gin.Context) {
	user := currentUser(c)
	if user == nil || !user.IsAdmin() {
		fail(c, service.ErrForbidden)
		return
	}
	if !a.limiter.Allow("license-issue:"+strconv.FormatInt(user.ID, 10), 20, 10*time.Minute) {
		fail(c, service.ErrRateLimited)
		return
	}
	var req struct {
		Customer  string   `json:"customer"`
		ValidDays int      `json:"valid_days"`
		Features  []string `json:"features"`
		MaxUsers  int      `json:"max_users"`
	}
	if !bindJSON(c, &req) {
		return
	}
	status, err := a.license.Issue(user, service.LicenseIssueInput{
		Customer:  req.Customer,
		ValidDays: req.ValidDays,
		Features:  req.Features,
		MaxUsers:  req.MaxUsers,
	}, requestMeta(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, status)
}
