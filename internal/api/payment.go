package api

import (
	"net/http"

	"org-portal/internal/model"
	"org-portal/internal/service"

	"github.com/gin-gonic/gin"
)

// --- Administrator recharge configuration ---------------------------------

func (a *App) handleGetPaymentConfig(c *gin.Context) {
	cfg, err := a.payment.GetPaymentConfig(currentUser(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, cfg)
}

func (a *App) handleUpdatePaymentConfig(c *gin.Context) {
	var req service.PaymentConfig
	if !bindJSON(c, &req) {
		return
	}
	cfg, err := a.payment.SavePaymentConfig(currentUser(c), req, requestMeta(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, cfg)
}

// handleVerifyWechatPayment checks the stored WeChat Pay credentials against
// the live gateway and reports whether the signature chain works.
func (a *App) handleVerifyWechatPayment(c *gin.Context) {
	if err := a.payment.VerifyWechat(currentUser(c)); err != nil {
		respond(c, http.StatusOK, gin.H{"ok": false, "message": err.Error()})
		return
	}
	respond(c, http.StatusOK, gin.H{"ok": true, "message": ""})
}

// handleVerifyAlipayPayment checks the stored Alipay credentials against the
// live gateway and reports whether the signature chain works.
func (a *App) handleVerifyAlipayPayment(c *gin.Context) {
	if err := a.payment.VerifyAlipay(currentUser(c)); err != nil {
		respond(c, http.StatusOK, gin.H{"ok": false, "message": err.Error()})
		return
	}
	respond(c, http.StatusOK, gin.H{"ok": true, "message": ""})
}

// --- Self-service recharge (personal wallet) ------------------------------

func (a *App) handleMyRechargeOptions(c *gin.Context) {
	view, err := a.payment.RechargeOptions(currentUser(c), model.WalletOwnerUser, currentUser(c).ID)
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, view)
}

func (a *App) handleCreateMyRecharge(c *gin.Context) {
	var req service.CreateRechargeOrderInput
	if !bindJSON(c, &req) {
		return
	}
	view, err := a.payment.CreateRechargeOrder(currentUser(c), model.WalletOwnerUser, currentUser(c).ID, req, requestMeta(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, view)
}

func (a *App) handleGetMyRecharge(c *gin.Context) {
	paymentNo, ok := pathString(c, "paymentNo")
	if !ok {
		return
	}
	view, err := a.payment.GetRechargeOrder(currentUser(c), model.WalletOwnerUser, currentUser(c).ID, paymentNo)
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, view)
}

func (a *App) handleListMyRecharges(c *gin.Context) {
	view, err := a.payment.ListRecharges(currentUser(c), model.WalletOwnerUser, currentUser(c).ID, 50)
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, view)
}

// --- Self-service recharge (organization wallet) ---------------------------

func (a *App) handleOrgRechargeOptions(c *gin.Context) {
	orgID, ok := pathID(c, "orgId")
	if !ok {
		return
	}
	view, err := a.payment.RechargeOptions(currentUser(c), model.WalletOwnerOrg, orgID)
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, view)
}

func (a *App) handleCreateOrgRecharge(c *gin.Context) {
	orgID, ok := pathID(c, "orgId")
	if !ok {
		return
	}
	var req service.CreateRechargeOrderInput
	if !bindJSON(c, &req) {
		return
	}
	view, err := a.payment.CreateRechargeOrder(currentUser(c), model.WalletOwnerOrg, orgID, req, requestMeta(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, view)
}

func (a *App) handleGetOrgRecharge(c *gin.Context) {
	orgID, ok := pathID(c, "orgId")
	if !ok {
		return
	}
	paymentNo, ok := pathString(c, "paymentNo")
	if !ok {
		return
	}
	view, err := a.payment.GetRechargeOrder(currentUser(c), model.WalletOwnerOrg, orgID, paymentNo)
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, view)
}

func (a *App) handleListOrgRecharges(c *gin.Context) {
	orgID, ok := pathID(c, "orgId")
	if !ok {
		return
	}
	view, err := a.payment.ListRecharges(currentUser(c), model.WalletOwnerOrg, orgID, 50)
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, view)
}

// --- Payment channel callbacks (public, no session) ------------------------

// handleWechatNotify consumes the WeChat Pay V3 callback. The raw body is
// part of the signature, so it is read before any parsing.
func (a *App) handleWechatNotify(c *gin.Context) {
	body, err := c.GetRawData()
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": "FAIL", "message": "read body failed"})
		return
	}
	if err := a.payment.CompleteWechatNotify(c.Request.Header, body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": "FAIL", "message": "verification failed"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": "SUCCESS", "message": "成功"})
}

// handleAlipayNotify consumes the Alipay asynchronous notification. The
// gateway expects the literal body "success" once the notification is
// accepted; anything else makes it retry.
func (a *App) handleAlipayNotify(c *gin.Context) {
	if err := c.Request.ParseForm(); err != nil {
		c.String(http.StatusBadRequest, "fail")
		return
	}
	if err := a.payment.CompleteAlipayNotify(c.Request.PostForm); err != nil {
		c.String(http.StatusBadRequest, "fail")
		return
	}
	c.String(http.StatusOK, "success")
}
