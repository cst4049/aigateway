package payment

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"org-portal/internal/model"
	"org-portal/internal/payment/alipay"
	"org-portal/internal/payment/wechat"
	"org-portal/internal/service/common"

	"gorm.io/gorm/clause"
)

const paymentConfigKey = "payment_config"

// paymentConfigMask replaces stored secrets in the administrator view. The
// save path treats the mask as "unchanged" so the frontend can echo the
// masked config back without clearing credentials.
const paymentConfigMask = "********"

// PaymentConfig is the administrator-editable self-service recharge
// configuration. It is stored as one JSON system setting so the merchant
// credentials never appear in environment files, and the private keys are
// written once by an administrator through the audited settings endpoint.
type PaymentConfig struct {
	Enabled bool `json:"enabled"`
	// WeChat Pay V3 (Native). The private key is the merchant certificate key
	// in PEM form; the serial is the certificate serial the platform expects
	// on every request signature.
	WechatEnabled    bool   `json:"wechat_enabled"`
	WechatAppID      string `json:"wechat_app_id"`
	WechatMchID      string `json:"wechat_mch_id"`
	WechatSerialNo   string `json:"wechat_serial_no"`
	WechatPrivateKey string `json:"wechat_private_key"`
	WechatAPIv3Key   string `json:"wechat_api_v3_key"`
	// WechatNotifyURL is the public HTTPS callback address, for example
	// https://pay.example.com/api/payment/wechat/notify.
	WechatNotifyURL string `json:"wechat_notify_url"`
	// Alipay (当面付 precreate). The private key signs requests; the public key
	// is Alipay's own key used to verify asynchronous notifications.
	AlipayEnabled    bool   `json:"alipay_enabled"`
	AlipayAppID      string `json:"alipay_app_id"`
	AlipayPrivateKey string `json:"alipay_private_key"`
	AlipayPublicKey  string `json:"alipay_public_key"`
	AlipayNotifyURL  string `json:"alipay_notify_url"`
	// AlipaySandbox points the channel at the open-platform sandbox gateway,
	// so the whole flow can be exercised before a real merchant account exists.
	AlipaySandbox bool `json:"alipay_sandbox"`
	// Presets are the quick amounts shown in the recharge dialog, in micros.
	Presets []int64 `json:"presets"`
	// CustomAmount allows free-form amounts inside the bounds. Zero bounds
	// mean no custom amounts even when enabled.
	CustomEnabled   bool  `json:"custom_enabled"`
	CustomMinMicros int64 `json:"custom_min_micros"`
	CustomMaxMicros int64 `json:"custom_max_micros"`
	TimeoutMinutes  int   `json:"timeout_minutes"`
}

// sanitize drops trailing whitespace and enforces bounds before the config is
// stored or used. Timeout below one minute falls back to the default.
func (c PaymentConfig) sanitize() PaymentConfig {
	c.WechatAppID = trimConfig(c.WechatAppID)
	c.WechatMchID = trimConfig(c.WechatMchID)
	c.WechatSerialNo = trimConfig(c.WechatSerialNo)
	c.WechatPrivateKey = trimConfig(c.WechatPrivateKey)
	c.WechatAPIv3Key = trimConfig(c.WechatAPIv3Key)
	c.WechatNotifyURL = trimConfig(c.WechatNotifyURL)
	c.AlipayAppID = trimConfig(c.AlipayAppID)
	c.AlipayPrivateKey = trimConfig(c.AlipayPrivateKey)
	c.AlipayPublicKey = trimConfig(c.AlipayPublicKey)
	c.AlipayNotifyURL = trimConfig(c.AlipayNotifyURL)
	if c.TimeoutMinutes < 1 || c.TimeoutMinutes > 120 {
		c.TimeoutMinutes = 30
	}
	presets := make([]int64, 0, len(c.Presets))
	seen := map[int64]bool{}
	for _, amount := range c.Presets {
		if amount <= 0 || amount > common.MaxWalletAmountMicros || seen[amount] {
			continue
		}
		seen[amount] = true
		presets = append(presets, amount)
	}
	c.Presets = presets
	return c
}

// wechatReady reports whether the WeChat Native channel has every credential.
func (c PaymentConfig) wechatReady() bool {
	return c.WechatEnabled && c.WechatAppID != "" && c.WechatMchID != "" &&
		c.WechatSerialNo != "" && c.WechatPrivateKey != "" && c.WechatAPIv3Key != "" &&
		c.WechatNotifyURL != ""
}

// alipayReady reports whether the Alipay precreate channel is complete.
func (c PaymentConfig) alipayReady() bool {
	return c.AlipayEnabled && c.AlipayAppID != "" && c.AlipayPrivateKey != "" &&
		c.AlipayPublicKey != "" && c.AlipayNotifyURL != ""
}

// wechatConfig maps the stored settings onto the channel client config.
func (c PaymentConfig) wechatConfig() wechat.Config {
	return wechat.Config{
		AppID:      c.WechatAppID,
		MchID:      c.WechatMchID,
		SerialNo:   c.WechatSerialNo,
		PrivateKey: c.WechatPrivateKey,
		APIv3Key:   c.WechatAPIv3Key,
		NotifyURL:  c.WechatNotifyURL,
	}
}

// alipayConfig maps the stored settings onto the channel client config.
func (c PaymentConfig) alipayConfig() alipay.Config {
	return alipay.Config{
		AppID:           c.AlipayAppID,
		PrivateKey:      c.AlipayPrivateKey,
		AlipayPublicKey: c.AlipayPublicKey,
		NotifyURL:       c.AlipayNotifyURL,
		Sandbox:         c.AlipaySandbox,
	}
}

func trimConfig(value string) string {
	return strings.TrimSpace(value)
}

// maskConfig hides the secret fields for the administrator view.
func maskConfig(cfg PaymentConfig) PaymentConfig {
	mask := func(value string) string {
		if value == "" {
			return ""
		}
		return paymentConfigMask
	}
	cfg.WechatPrivateKey = mask(cfg.WechatPrivateKey)
	cfg.WechatAPIv3Key = mask(cfg.WechatAPIv3Key)
	cfg.AlipayPrivateKey = mask(cfg.AlipayPrivateKey)
	cfg.AlipayPublicKey = mask(cfg.AlipayPublicKey)
	return cfg
}

// unmaskConfig restores masked secret fields from the stored configuration.
func unmaskConfig(input, stored PaymentConfig) PaymentConfig {
	keep := func(masked, existing string) string {
		if masked == paymentConfigMask {
			return existing
		}
		return masked
	}
	input.WechatPrivateKey = keep(input.WechatPrivateKey, stored.WechatPrivateKey)
	input.WechatAPIv3Key = keep(input.WechatAPIv3Key, stored.WechatAPIv3Key)
	input.AlipayPrivateKey = keep(input.AlipayPrivateKey, stored.AlipayPrivateKey)
	input.AlipayPublicKey = keep(input.AlipayPublicKey, stored.AlipayPublicKey)
	return input
}

// paymentConfigCache caches the parsed payment configuration. A short TTL
// keeps administrator edits visible quickly without hitting the settings
// table on every recharge request.
type paymentConfigCache struct {
	value   PaymentConfig
	expires time.Time
	loaded  bool
}

func (s *Service) paymentConfig() (PaymentConfig, error) {
	s.paymentCfgLock.Lock()
	defer s.paymentCfgLock.Unlock()
	now := time.Now()
	if s.paymentCfg.loaded && now.Before(s.paymentCfg.expires) {
		return s.paymentCfg.value, nil
	}
	var row model.SystemSetting
	err := s.db.Select("value").Where("key = ?", paymentConfigKey).First(&row).Error
	if err != nil {
		// A missing row means the feature was never configured; sanitize keeps
		// the slice fields non-nil so they marshal as JSON arrays.
		s.paymentCfg.value, s.paymentCfg.loaded, s.paymentCfg.expires = PaymentConfig{}.sanitize(), true, now.Add(30*time.Second)
		return s.paymentCfg.value, nil
	}
	var cfg PaymentConfig
	if err := json.Unmarshal([]byte(row.Value), &cfg); err != nil {
		return PaymentConfig{}, err
	}
	cfg = cfg.sanitize()
	s.paymentCfg.value, s.paymentCfg.loaded, s.paymentCfg.expires = cfg, true, now.Add(30*time.Second)
	return cfg, nil
}

func (s *Service) invalidatePaymentConfig() {
	s.paymentCfgLock.Lock()
	defer s.paymentCfgLock.Unlock()
	s.paymentCfg.loaded = false
}

// GetPaymentConfig returns the recharge configuration with the secret fields
// masked. Only administrators may read it.
func (s *Service) GetPaymentConfig(actor *model.User) (PaymentConfig, error) {
	if actor == nil || !actor.IsStaff() {
		return PaymentConfig{}, common.ErrForbidden
	}
	cfg, err := s.paymentConfig()
	if err != nil {
		return PaymentConfig{}, err
	}
	return maskConfig(cfg), nil
}

// SavePaymentConfig validates and stores the recharge configuration. Only the
// plaintext keys an administrator re-entered are replaced, so the frontend can
// submit masked values without clearing stored credentials.
func (s *Service) SavePaymentConfig(actor *model.User, input PaymentConfig, meta common.RequestMeta) (PaymentConfig, error) {
	if actor == nil || !actor.IsStaff() {
		return PaymentConfig{}, common.ErrForbidden
	}
	var stored PaymentConfig
	var row model.SystemSetting
	if err := s.db.Select("value").Where("key = ?", paymentConfigKey).First(&row).Error; err == nil {
		_ = json.Unmarshal([]byte(row.Value), &stored)
	}
	input = unmaskConfig(input, stored)
	cfg := input.sanitize()
	if cfg.Enabled && !cfg.WechatEnabled && !cfg.AlipayEnabled {
		return PaymentConfig{}, common.NewFieldError(400, "invalid_payment_config", "Enable at least one payment channel",
			map[string]string{"enabled": "Enable WeChat or Alipay first"})
	}
	if cfg.Enabled && cfg.WechatEnabled && !cfg.wechatReady() {
		return PaymentConfig{}, common.NewFieldError(400, "invalid_payment_config", "The WeChat Pay credentials are incomplete",
			map[string]string{"wechat": "Fill in every WeChat Pay field"})
	}
	if cfg.Enabled && cfg.AlipayEnabled && !cfg.alipayReady() {
		return PaymentConfig{}, common.NewFieldError(400, "invalid_payment_config", "The Alipay credentials are incomplete",
			map[string]string{"alipay": "Fill in every Alipay field"})
	}
	if cfg.CustomEnabled && cfg.CustomMinMicros > 0 && cfg.CustomMaxMicros > 0 && cfg.CustomMinMicros > cfg.CustomMaxMicros {
		return PaymentConfig{}, common.NewFieldError(400, "invalid_payment_config", "The custom amount bounds are inverted",
			map[string]string{"custom_min_micros": "The minimum must not exceed the maximum"})
	}
	encoded, err := json.Marshal(cfg)
	if err != nil {
		return PaymentConfig{}, err
	}
	if err := s.db.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "key"}}, DoUpdates: clause.AssignmentColumns([]string{"value", "updated_at"})}).
		Create(&model.SystemSetting{Key: paymentConfigKey, Value: string(encoded), UpdatedAt: time.Now()}).Error; err != nil {
		return PaymentConfig{}, err
	}
	s.invalidatePaymentConfig()
	s.audit.Record(actor, nil, "payment_config.update", map[string]any{
		"enabled": cfg.Enabled, "wechat": cfg.WechatEnabled, "alipay": cfg.AlipayEnabled,
	}, meta)
	return cfg, nil
}

// wechatClient returns the channel client for the current credentials,
// rebuilding it when the administrator edited the configuration.
func (s *Service) wechatClient(cfg PaymentConfig) (*wechat.Client, error) {
	fingerprint := strings.Join([]string{cfg.WechatAppID, cfg.WechatMchID, cfg.WechatSerialNo, cfg.WechatPrivateKey, cfg.WechatAPIv3Key}, "\x00")
	s.clientMu.Lock()
	defer s.clientMu.Unlock()
	if s.wechatCl != nil && s.wechatKey == fingerprint {
		return s.wechatCl, nil
	}
	client, err := wechat.NewClient(context.Background(), cfg.wechatConfig())
	if err != nil {
		return nil, err
	}
	s.wechatCl, s.wechatKey = client, fingerprint
	return client, nil
}

// alipayClient returns the channel client for the current credentials,
// rebuilding it when the administrator edited the configuration.
func (s *Service) alipayClient(cfg PaymentConfig) (*alipay.Client, error) {
	fingerprint := strings.Join([]string{cfg.AlipayAppID, cfg.AlipayPrivateKey, cfg.AlipayPublicKey, strconv.FormatBool(cfg.AlipaySandbox)}, "\x00")
	s.clientMu.Lock()
	defer s.clientMu.Unlock()
	if s.alipayCl != nil && s.alipayKey == fingerprint {
		return s.alipayCl, nil
	}
	client, err := alipay.NewClient(cfg.alipayConfig())
	if err != nil {
		return nil, err
	}
	s.alipayCl, s.alipayKey = client, fingerprint
	return client, nil
}
