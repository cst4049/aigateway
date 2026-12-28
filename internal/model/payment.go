package model

import "time"

// Payment order statuses. A pending order that passes its expiry time is
// closed lazily; the channel may still confirm an in-flight payment, so a
// late callback wins over the close only while the row is still pending.
const (
	PaymentStatusPending = "pending"
	PaymentStatusPaid    = "paid"
	PaymentStatusClosed  = "closed"
)

// Payment channels supported by the self-service recharge.
const (
	PaymentChannelWechat = "wechat"
	PaymentChannelAlipay = "alipay"
)

// PaymentOrder is one self-service recharge attempt through an official
// payment channel. The order is created before the payer scans the QR code
// and only a verified channel callback moves it to paid, which credits the
// wallet exactly once.
type PaymentOrder struct {
	ID        int64  `json:"id" gorm:"primaryKey;autoIncrement"`
	PaymentNo string `json:"payment_no" gorm:"size:32;uniqueIndex"`
	// Channel is the payment channel chosen at creation: wechat or alipay.
	Channel string `json:"channel" gorm:"size:16;not null"`
	// OwnerType and OwnerID name the wallet this order credits: the same
	// wallet_transaction owner pair used by staff recharges.
	OwnerType    string `json:"owner_type" gorm:"size:16;not null"`
	OwnerID      int64  `json:"owner_id" gorm:"not null;index:idx_payment_order_owner,priority:2"`
	AmountMicros int64  `json:"amount_micros" gorm:"not null"`
	Status       string `json:"status" gorm:"size:16;not null;index"`
	// CreatedBy is the account that placed the order; the wallet transaction
	// created on payment carries it as its operator.
	CreatedBy int64 `json:"created_by" gorm:"not null;default:0"`
	// TradeNo is the channel-side transaction id recorded for reconciliation.
	TradeNo   string     `json:"trade_no" gorm:"size:64"`
	PaidAt    *time.Time `json:"paid_at,omitempty"`
	ExpiresAt time.Time  `json:"expires_at" gorm:"not null"`
	CreatedAt time.Time  `json:"created_at" gorm:"index"`
}

func (PaymentOrder) TableName() string {
	return "payment_orders"
}
