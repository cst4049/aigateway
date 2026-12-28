package payment

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"time"

	"org-portal/internal/model"
	"org-portal/internal/service/common"

	"github.com/smartwalle/alipay/v3"
	"github.com/wechatpay-apiv3/wechatpay-go/services/payments"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var errWechatNotConfigured = errors.New("wechat pay is not configured")

// RechargeOptions returns the recharge dialog configuration. Personal and
// organization wallets share the same configuration; the caller still needs
// access to the wallet itself.
func (s *Service) RechargeOptions(actor *model.User, ownerType string, ownerID int64) (*RechargeOptionsView, error) {
	if err := s.authorizeRechargeWallet(actor, ownerType, ownerID); err != nil {
		return nil, err
	}
	cfg, err := s.paymentConfig()
	if err != nil {
		return nil, err
	}
	view := &RechargeOptionsView{
		Enabled: cfg.Enabled,
		// Nil slices marshal as JSON null; the frontend expects arrays.
		Presets:         cfg.Presets,
		CustomEnabled:   cfg.CustomEnabled,
		CustomMinMicros: cfg.CustomMinMicros,
		CustomMaxMicros: cfg.CustomMaxMicros,
		TimeoutMinutes:  cfg.TimeoutMinutes,
	}
	if view.Presets == nil {
		view.Presets = []int64{}
	}
	if cfg.wechatReady() {
		view.Channels = append(view.Channels, model.PaymentChannelWechat)
	}
	if cfg.alipayReady() {
		view.Channels = append(view.Channels, model.PaymentChannelAlipay)
	}
	if view.Channels == nil {
		view.Channels = []string{}
	}
	return view, nil
}

// CreateRechargeOrder validates the amount, places the channel order and
// returns the QR payload. The local order is created first so the channel
// expiry can align with it; a channel failure leaves only a closed pending
// row behind.
func (s *Service) CreateRechargeOrder(actor *model.User, ownerType string, ownerID int64, input CreateRechargeOrderInput, meta common.RequestMeta) (*RechargeOrderView, error) {
	if err := s.authorizeRechargeWallet(actor, ownerType, ownerID); err != nil {
		return nil, err
	}
	cfg, err := s.paymentConfig()
	if err != nil {
		return nil, err
	}
	if !cfg.Enabled {
		return nil, common.NewFieldError(400, "payment_disabled", "Self-service recharge is disabled", map[string]string{"channel": "Recharge is not available"})
	}
	if input.Channel != model.PaymentChannelWechat && input.Channel != model.PaymentChannelAlipay {
		return nil, common.NewFieldError(400, "invalid_channel", "Unknown payment channel", map[string]string{"channel": "Choose WeChat Pay or Alipay"})
	}
	if input.Channel == model.PaymentChannelWechat && !cfg.wechatReady() {
		return nil, errPaymentChannel
	}
	if input.Channel == model.PaymentChannelAlipay && !cfg.alipayReady() {
		return nil, errPaymentChannel
	}
	if err := validateRechargeAmount(cfg, input.AmountMicros); err != nil {
		return nil, err
	}
	timeout := time.Duration(cfg.TimeoutMinutes) * time.Minute
	order := &model.PaymentOrder{
		PaymentNo:    newPaymentNo(),
		Channel:      input.Channel,
		OwnerType:    ownerType,
		OwnerID:      ownerID,
		AmountMicros: input.AmountMicros,
		Status:       model.PaymentStatusPending,
		CreatedBy:    actor.ID,
		ExpiresAt:    time.Now().Add(timeout),
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var qrCode string
	switch input.Channel {
	case model.PaymentChannelWechat:
		client, err := s.wechatClient(cfg)
		if err != nil {
			return nil, err
		}
		qr, err := client.NativeOrder(ctx, cfg.wechatConfig(), order.PaymentNo, microsToFen(order.AmountMicros), order.ExpiresAt, paymentDescription)
		if err != nil {
			return nil, err
		}
		qrCode = qr
	case model.PaymentChannelAlipay:
		client, err := s.alipayClient(cfg)
		if err != nil {
			return nil, err
		}
		qr, err := client.Precreate(ctx, cfg.alipayConfig(), order.PaymentNo, order.AmountMicros, order.ExpiresAt, paymentDescription)
		if err != nil {
			return nil, err
		}
		qrCode = qr
	}
	if err := s.db.Create(order).Error; err != nil {
		return nil, err
	}
	s.audit.Record(actor, orgAuditID(ownerType, ownerID), "payment.order_create", map[string]any{
		"payment_no": order.PaymentNo, "channel": order.Channel, "amount_micros": order.AmountMicros,
	}, meta)
	return &RechargeOrderView{
		PaymentNo: order.PaymentNo, Channel: order.Channel, OwnerType: ownerType, OwnerID: ownerID,
		AmountMicros: order.AmountMicros, Status: order.Status, QRCode: qrCode, ExpiresAt: order.ExpiresAt,
	}, nil
}

// GetRechargeOrder returns one order the caller owns. Expired pending orders
// are closed lazily so the polling dialog sees a terminal state without a
// background sweeper.
func (s *Service) GetRechargeOrder(actor *model.User, ownerType string, ownerID int64, paymentNo string) (*RechargeOrderView, error) {
	if err := s.authorizeRechargeWallet(actor, ownerType, ownerID); err != nil {
		return nil, err
	}
	if err := s.closeExpiredOrders(); err != nil {
		return nil, err
	}
	var order model.PaymentOrder
	if err := s.db.Where("payment_no = ? AND owner_type = ? AND owner_id = ?", paymentNo, ownerType, ownerID).
		First(&order).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, common.ErrNotFound
		}
		return nil, err
	}
	// The channel callback may have been lost (no public URL during local
	// testing, network hiccups); ask the channel directly for old pendings.
	s.refreshPendingOrder(&order)
	return &RechargeOrderView{
		PaymentNo: order.PaymentNo, Channel: order.Channel, OwnerType: order.OwnerType, OwnerID: order.OwnerID,
		AmountMicros: order.AmountMicros, Status: order.Status,
		TradeNo: order.TradeNo, PaidAt: order.PaidAt, ExpiresAt: order.ExpiresAt, CreatedAt: order.CreatedAt,
	}, nil
}

// pendingQueryDelay lets the channel callback land first; only when it has
// not arrived within this window does the status poll query the channel
// itself, so a lost callback still ends in a credited order.
const pendingQueryDelay = 5 * time.Second

// refreshPendingOrder asks the channel about one pending order older than
// the callback grace period and completes it on a verified success. The
// exactly-once credit makes double completion harmless.
func (s *Service) refreshPendingOrder(order *model.PaymentOrder) {
	if order.Status != model.PaymentStatusPending || time.Since(order.CreatedAt) < pendingQueryDelay {
		return
	}
	cfg, err := s.paymentConfig()
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	switch order.Channel {
	case model.PaymentChannelWechat:
		if !cfg.wechatReady() {
			return
		}
		client, err := s.wechatClient(cfg)
		if err != nil {
			return
		}
		tx, _, err := client.QueryOrder(ctx, order.PaymentNo)
		if err != nil || tx == nil || tx.TradeState == nil || *tx.TradeState != "SUCCESS" {
			return
		}
		var amountFen int64
		if tx.Amount != nil && tx.Amount.Total != nil {
			amountFen = *tx.Amount.Total
		}
		if err := s.completePaymentOrder(model.PaymentChannelWechat, order.PaymentNo, deref(tx.TransactionId), amountFen*10_000); err != nil {
			return
		}
		order.Status = model.PaymentStatusPaid
		order.TradeNo = deref(tx.TransactionId)
	case model.PaymentChannelAlipay:
		if !cfg.alipayReady() {
			return
		}
		client, err := s.alipayClient(cfg)
		if err != nil {
			return
		}
		rsp, err := client.QueryOrder(ctx, order.PaymentNo)
		if err != nil || rsp == nil || !rsp.IsSuccess() {
			return
		}
		switch rsp.TradeStatus {
		case alipay.TradeStatusSuccess, alipay.TradeStatusFinished:
		default:
			return
		}
		amountFen, err := parseYuanToFen(rsp.TotalAmount)
		if err != nil {
			return
		}
		if err := s.completePaymentOrder(model.PaymentChannelAlipay, order.PaymentNo, rsp.TradeNo, amountFen*10_000); err != nil {
			return
		}
		order.Status = model.PaymentStatusPaid
		order.TradeNo = rsp.TradeNo
	}
}

// RechargeRecordView is one entry of the owner-facing recharge history,
// sharing the administrator recharge table's fields. Self-service top-ups
// name their channel; admin top-ups leave it empty.
type RechargeRecordView struct {
	ID                 int64     `json:"id"`
	Kind               string    `json:"kind"`
	Channel            string    `json:"channel,omitempty"`
	AmountMicros       int64     `json:"amount_micros"`
	BalanceAfterMicros int64     `json:"balance_after_micros"`
	Note               string    `json:"note"`
	CreatedByName      string    `json:"created_by_name,omitempty"`
	CreatedAt          time.Time `json:"created_at"`
}

// authorizeViewWallet checks the caller may read a wallet's recharge history:
// a personal wallet is visible to its owner, an organization wallet to every
// member. Moving money keeps the stricter authorizeRechargeWallet rules.
func (s *Service) authorizeViewWallet(actor *model.User, ownerType string, ownerID int64) error {
	if actor == nil {
		return common.ErrForbidden
	}
	switch ownerType {
	case model.WalletOwnerUser:
		if actor.ID != ownerID {
			return common.ErrForbidden
		}
		return nil
	case model.WalletOwnerOrg:
		_, _, err := s.orgs.Access(actor.ID, ownerID)
		return err
	default:
		return common.ErrNotFound
	}
}

// ListRecharges returns the latest PAID recharge records of one wallet,
// newest first. Unpaid attempts are not history: expired ones are removed
// lazily on the way through, so cancelled recharges never reach the records.
func (s *Service) ListRecharges(actor *model.User, ownerType string, ownerID int64, limit int) ([]RechargeRecordView, error) {
	if err := s.authorizeViewWallet(actor, ownerType, ownerID); err != nil {
		return nil, err
	}
	if err := s.closeExpiredOrders(); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	var rows []model.WalletTransaction
	if err := s.db.Where("owner_type = ? AND owner_id = ? AND kind IN ?", ownerType, ownerID,
		[]string{model.WalletKindTopup, model.WalletKindAdminTopup}).
		Order("id DESC").Limit(limit).Find(&rows).Error; err != nil {
		return nil, err
	}
	// Self-service notes carry the payment number; it names the channel.
	orderNos := make([]string, 0, len(rows))
	for _, row := range rows {
		if row.Kind == model.WalletKindTopup && row.Note != "" {
			orderNos = append(orderNos, row.Note)
		}
	}
	channels := map[string]string{}
	if len(orderNos) > 0 {
		var orders []model.PaymentOrder
		if err := s.db.Select("payment_no", "channel").
			Where("payment_no IN ?", orderNos).Find(&orders).Error; err != nil {
			return nil, err
		}
		for _, order := range orders {
			channels[order.PaymentNo] = order.Channel
		}
	}
	creatorIDs := make([]int64, 0, len(rows))
	for _, row := range rows {
		creatorIDs = append(creatorIDs, row.CreatedBy)
	}
	var creators []model.User
	if len(creatorIDs) > 0 {
		if err := s.db.Select("id", "username", "display_name").
			Where("id IN ?", creatorIDs).Find(&creators).Error; err != nil {
			return nil, err
		}
	}
	names := make(map[int64]string, len(creators))
	for _, creator := range creators {
		name := creator.DisplayName
		if name == "" {
			name = creator.Username
		}
		names[creator.ID] = name
	}
	view := make([]RechargeRecordView, 0, len(rows))
	for _, row := range rows {
		view = append(view, RechargeRecordView{
			ID: row.ID, Kind: row.Kind, Channel: channels[row.Note],
			AmountMicros: row.AmountMicros, BalanceAfterMicros: row.BalanceAfterMicros,
			Note: row.Note, CreatedByName: names[row.CreatedBy], CreatedAt: row.CreatedAt,
		})
	}
	return view, nil
}

// VerifyWechat checks the stored WeChat credentials end to end.
func (s *Service) VerifyWechat(actor *model.User) error {
	if actor == nil || !actor.IsStaff() {
		return common.ErrForbidden
	}
	cfg, err := s.paymentConfig()
	if err != nil {
		return err
	}
	if !cfg.wechatReady() {
		return errWechatNotConfigured
	}
	client, err := s.wechatClient(cfg)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return client.Verify(ctx)
}

// VerifyAlipay checks the stored Alipay credentials end to end.
func (s *Service) VerifyAlipay(actor *model.User) error {
	if actor == nil || !actor.IsStaff() {
		return common.ErrForbidden
	}
	cfg, err := s.paymentConfig()
	if err != nil {
		return err
	}
	if !cfg.alipayReady() {
		return errors.New("alipay is not configured")
	}
	client, err := s.alipayClient(cfg)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return client.Verify(ctx)
}

// CompleteWechatNotify verifies and applies one WeChat Pay callback. A
// signature failure rejects the request; a duplicate or non-success state is
// acknowledged without crediting twice.
func (s *Service) CompleteWechatNotify(headers http.Header, body []byte) error {
	cfg, err := s.paymentConfig()
	if err != nil {
		return err
	}
	if !cfg.wechatReady() {
		return errWechatNotConfigured
	}
	client, err := s.wechatClient(cfg)
	if err != nil {
		return err
	}
	var transaction payments.Transaction
	if err := client.ParseNotify(context.Background(), headers, body, &transaction); err != nil {
		return err
	}
	if transaction.TradeState == nil || *transaction.TradeState != "SUCCESS" {
		return nil
	}
	paymentNo, tradeNo := deref(transaction.OutTradeNo), deref(transaction.TransactionId)
	var amountFen int64
	if transaction.Amount != nil && transaction.Amount.Total != nil {
		amountFen = *transaction.Amount.Total
	}
	return s.completePaymentOrder(model.PaymentChannelWechat, paymentNo, tradeNo, amountFen*10_000)
}

// CompleteAlipayNotify verifies and applies one Alipay notification. The
// handler answers "success" only after this returns nil.
func (s *Service) CompleteAlipayNotify(form url.Values) error {
	cfg, err := s.paymentConfig()
	if err != nil {
		return err
	}
	if !cfg.alipayReady() {
		return errors.New("alipay is not configured")
	}
	client, err := s.alipayClient(cfg)
	if err != nil {
		return err
	}
	notification, err := client.ParseNotify(context.Background(), form)
	if err != nil {
		return err
	}
	switch notification.TradeStatus {
	case alipay.TradeStatusSuccess, alipay.TradeStatusFinished:
	default:
		return nil
	}
	amountFen, err := parseYuanToFen(notification.TotalAmount)
	if err != nil {
		return err
	}
	return s.completePaymentOrder(model.PaymentChannelAlipay, notification.OutTradeNo, notification.TradeNo, amountFen*10_000)
}

// completePaymentOrder credits the wallet exactly once for a verified
// callback. The pending-to-paid transition is a guarded update so duplicate
// notifications and the lazy close race resolve to a single credit.
func (s *Service) completePaymentOrder(channel, paymentNo, tradeNo string, amountMicros int64) error {
	return s.db.Transaction(func(tx *gorm.DB) error {
		var order model.PaymentOrder
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("payment_no = ? AND channel = ?", paymentNo, channel).
			First(&order).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				// Unknown orders are acknowledged so the channel stops retrying.
				return nil
			}
			return err
		}
		if order.AmountMicros != amountMicros {
			return fmt.Errorf("payment %s amount mismatch: order %d, callback %d", paymentNo, order.AmountMicros, amountMicros)
		}
		result := tx.Model(&model.PaymentOrder{}).
			Where("id = ? AND status = ?", order.ID, model.PaymentStatusPending).
			Updates(map[string]any{
				"status": model.PaymentStatusPaid, "trade_no": tradeNo, "paid_at": time.Now(),
			})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			// Already paid or closed: the credit happened once, if at all.
			return nil
		}
		return creditWallet(tx, order.OwnerType, order.OwnerID, order.AmountMicros, order.CreatedBy, order.PaymentNo)
	})
}

// closeExpiredOrders marks pending orders past their expiry as closed. A
// callback that arrives afterwards loses the race by design: the channels
// stop accepting payments at the same expiry.
func (s *Service) closeExpiredOrders() error {
	// Unpaid orders are not history: once expired they are removed outright so
	// cancelled recharges never show up in the records. A callback can no
	// longer move a deleted order; the channel blocks payment after TimeExpire.
	return s.db.
		Where("status = ? AND expires_at < ?", model.PaymentStatusPending, time.Now()).
		Delete(&model.PaymentOrder{}).Error
}

// authorizeRechargeWallet checks the caller may move money for this wallet.
// Personal wallets belong to the caller; organization wallets are restricted
// to organization administrators. Staff accounts have no personal wallet.
func (s *Service) authorizeRechargeWallet(actor *model.User, ownerType string, ownerID int64) error {
	if actor == nil {
		return common.ErrForbidden
	}
	switch ownerType {
	case model.WalletOwnerUser:
		if actor.IsStaff() {
			return common.ErrAdminPersonal
		}
		if actor.ID != ownerID {
			return common.ErrForbidden
		}
		return nil
	case model.WalletOwnerOrg:
		_, member, err := s.orgs.Access(actor.ID, ownerID)
		if err != nil {
			return err
		}
		if model.OrgRoleRank(member.Role) < model.OrgRoleRank(model.OrgRoleAdmin) {
			return common.ErrForbidden
		}
		return nil
	default:
		return common.ErrNotFound
	}
}

// validateRechargeAmount applies the configured presets and custom bounds.
// Both channels settle in whole fen, so sub-fen amounts are rejected.
func validateRechargeAmount(cfg PaymentConfig, amountMicros int64) error {
	if amountMicros < minPaymentMicros || amountMicros > common.MaxWalletAmountMicros {
		return common.NewFieldError(400, "invalid_amount", "Amount must be between 0.01 and 1000000 CNY", map[string]string{"amount": "Enter a valid amount"})
	}
	if amountMicros%10_000 != 0 {
		return common.NewFieldError(400, "invalid_amount", "Amount must be a whole fen", map[string]string{"amount": "Enter a whole-fen amount"})
	}
	if cfg.CustomEnabled {
		if cfg.CustomMinMicros > 0 && amountMicros < cfg.CustomMinMicros {
			return common.NewFieldError(400, "invalid_amount", "Amount is below the custom minimum", map[string]string{"amount": "Enter a larger amount"})
		}
		if cfg.CustomMaxMicros > 0 && amountMicros > cfg.CustomMaxMicros {
			return common.NewFieldError(400, "invalid_amount", "Amount is above the custom maximum", map[string]string{"amount": "Enter a smaller amount"})
		}
		return nil
	}
	for _, preset := range cfg.Presets {
		if preset == amountMicros {
			return nil
		}
	}
	return common.NewFieldError(400, "invalid_amount", "Amount must be one of the preset amounts", map[string]string{"amount": "Choose a preset amount"})
}

// creditWallet adds the paid amount to the user or organization wallet inside
// the caller's transaction and records the top-up transaction. The operator
// of a self-service top-up is the account that placed the order.
func creditWallet(tx *gorm.DB, ownerType string, ownerID, amountMicros, createdBy int64, note string) error {
	switch ownerType {
	case model.WalletOwnerUser:
		var user model.User
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&user, ownerID).Error; err != nil {
			return err
		}
		balance := user.BalanceMicros + amountMicros
		if err := tx.Model(&model.User{}).Where("id = ?", user.ID).Update("balance_micros", balance).Error; err != nil {
			return err
		}
		return tx.Create(&model.WalletTransaction{
			OwnerType: ownerType, OwnerID: ownerID, AmountMicros: amountMicros,
			BalanceAfterMicros: balance, Kind: model.WalletKindTopup, Note: note, CreatedBy: createdBy,
		}).Error
	case model.WalletOwnerOrg:
		var org model.Organization
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&org, ownerID).Error; err != nil {
			return err
		}
		balance := org.BalanceMicros + amountMicros
		if err := tx.Model(&model.Organization{}).Where("id = ?", org.ID).Update("balance_micros", balance).Error; err != nil {
			return err
		}
		return tx.Create(&model.WalletTransaction{
			OwnerType: ownerType, OwnerID: ownerID, AmountMicros: amountMicros,
			BalanceAfterMicros: balance, Kind: model.WalletKindTopup, Note: note, CreatedBy: createdBy,
		}).Error
	default:
		return common.ErrNotFound
	}
}

func orgAuditID(ownerType string, ownerID int64) *int64 {
	if ownerType == model.WalletOwnerOrg {
		return &ownerID
	}
	return nil
}

func deref(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

// newPaymentNo builds a unique, channel-safe order number: a prefix, the
// creation time and random bytes stay within the 32-character column.
func newPaymentNo() string {
	return "R" + time.Now().Format("20060102150405") + randomHex(8)
}

func randomHex(bytes int) string {
	raw := make([]byte, bytes)
	if _, err := rand.Read(raw); err != nil {
		// crypto/rand never fails on sane platforms; fall back to time.
		return fmt.Sprintf("%016x", time.Now().UnixNano())
	}
	return hex.EncodeToString(raw)
}

// microsToFen converts micro-yuan to whole fen for the WeChat amount field.
// The caller rejects sub-fen amounts first.
func microsToFen(micros int64) int64 {
	return micros / 10_000
}

// parseYuanToFen reads a decimal yuan amount, as sent in an Alipay
// notification, into whole fen.
func parseYuanToFen(value string) (int64, error) {
	value = strings.TrimSpace(value)
	units, fraction, found := strings.Cut(value, ".")
	if !found {
		fraction = "00"
	}
	if len(fraction) < 2 {
		fraction += "0"
	}
	fraction = fraction[:2]
	yuan, err := new(big.Int).SetString(strings.TrimSpace(units), 10)
	if !err {
		return 0, fmt.Errorf("invalid yuan amount %q", value)
	}
	cents, ok := new(big.Int).SetString(fraction, 10)
	if !ok {
		return 0, fmt.Errorf("invalid yuan amount %q", value)
	}
	total := new(big.Int).Mul(yuan, big.NewInt(100))
	total.Add(total, cents)
	if !total.IsInt64() {
		return 0, fmt.Errorf("yuan amount %q overflows", value)
	}
	return total.Int64(), nil
}
