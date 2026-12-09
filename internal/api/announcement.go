package api

import (
	"net/http"

	"org-portal/internal/service"

	"github.com/gin-gonic/gin"
)

// handleListAnnouncements returns the active platform notices shown to users.
func (a *App) handleListAnnouncements(c *gin.Context) {
	items, err := a.announcements.ListActive()
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, items)
}

func (a *App) handleAdminListAnnouncements(c *gin.Context) {
	items, err := a.announcements.ListAll(currentUser(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, items)
}

func (a *App) handleAdminCreateAnnouncement(c *gin.Context) {
	var req service.AnnouncementInput
	if !bindJSON(c, &req) {
		return
	}
	item, err := a.announcements.Create(currentUser(c), req, requestMeta(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusCreated, item)
}

func (a *App) handleAdminUpdateAnnouncement(c *gin.Context) {
	announcementID, ok := pathID(c, "announcementId")
	if !ok {
		return
	}
	var req service.AnnouncementInput
	if !bindJSON(c, &req) {
		return
	}
	item, err := a.announcements.Update(currentUser(c), announcementID, req, requestMeta(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, item)
}

func (a *App) handleAdminDeleteAnnouncement(c *gin.Context) {
	announcementID, ok := pathID(c, "announcementId")
	if !ok {
		return
	}
	if err := a.announcements.Delete(currentUser(c), announcementID, requestMeta(c)); err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, gin.H{"ok": true})
}
