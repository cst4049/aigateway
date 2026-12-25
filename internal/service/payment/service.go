// Package payment owns the self-service recharge flow: the administrator
// configuration, the payment orders against the official WeChat Pay and
// Alipay channels, and the exactly-once wallet credit on a verified callback.
package payment

import (
	"errors"
	"sync"
	"time"

	"org-portal/internal/payment/alipay"
	"org-portal/internal/payment/wechat"
	"org-portal/internal/service/common"
	orgpkg "org-portal/internal/service/org"

	"gorm.io/gorm"
)

// paymentDescription is the order title both channels show to the payer.
const paymentDescription = "余额充值"

// minPaymentMicros keeps the QR orders above channel minimums; one cent is
// the smallest amount either channel accepts.
const minPaymentMicros = 10_000

var errPaymentChannel = errors.New("payment channel is unavailable")

// RechargeOptionsView is what the recharge dialog loads: the quick amounts,
// the custom-amount bounds and the channels that may be chosen.
type RechargeOptionsView struct {
	Enabled         bool     `json:"enabled"`
	Channels        []string `json:"channels"`
	Presets         []int64  `json:"presets"`
	CustomEnabled   bool     `json:"custom_enabled"`
	CustomMinMicros int64    `json:"custom_min_micros"`
	CustomMaxMicros int64    `json:"custom_max_micros"`
	TimeoutMinutes  int      `json:"timeout_minutes"`
}

// RechargeOrderView is one self-service recharge order: the QR code payload
// while pending, and the payment result afterwards.
type RechargeOrderView struct {
	PaymentNo    string     `json:"payment_no"`
	Channel      string     `json:"channel"`
	OwnerType    string     `json:"owner_type"`
	OwnerID      int64      `json:"owner_id"`
	AmountMicros int64      `json:"amount_micros"`
	Status       string     `json:"status"`
	QRCode       string     `json:"qr_code,omitempty"`
	TradeNo      string     `json:"trade_no,omitempty"`
	PaidAt       *time.Time `json:"paid_at,omitempty"`
	ExpiresAt    time.Time  `json:"expires_at"`
	CreatedAt    time.Time  `json:"created_at"`
}

// CreateRechargeOrderInput is one recharge attempt. The channel picks the
// payment method; the amount is validated against the configured presets and
// custom bounds before the order is placed.
type CreateRechargeOrderInput struct {
	Channel      string `json:"channel"`
	AmountMicros int64  `json:"amount_micros"`
}

// Service runs the recharge flow. The channel clients are rebuilt whenever
// the administrator edits the credentials; the cache keeps a fingerprint of
// the active config to avoid rebuilding per request.
type Service struct {
	db    *gorm.DB
	audit *common.AuditService
	orgs  *orgpkg.Service

	clientMu       sync.Mutex
	wechatKey      string
	wechatCl       *wechat.Client
	alipayKey      string
	alipayCl       *alipay.Client
	paymentCfgLock sync.Mutex
	paymentCfg     paymentConfigCache
}

func New(db *gorm.DB, audit *common.AuditService, orgs *orgpkg.Service) *Service {
	return &Service{db: db, audit: audit, orgs: orgs}
}
