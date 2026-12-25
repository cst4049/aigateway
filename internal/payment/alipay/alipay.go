// Package alipay wraps the smartwalle/alipay SDK for the subset the
// self-service recharge needs: 当面付 precreate, notification verification
// and a credential self-check.
package alipay

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"time"

	"github.com/smartwalle/alipay/v3"
)

// Config carries the merchant credentials of one Alipay channel.
type Config struct {
	AppID           string
	PrivateKey      string // application private key, RSA2
	AlipayPublicKey string // Alipay's own public key, verifies notifications
	NotifyURL       string
	// Sandbox points the client at the open-platform sandbox gateway, which
	// accepts the sandbox app's credentials and pays from the sandbox wallet.
	Sandbox bool
}

// Client owns one configured SDK client.
type Client struct {
	client *alipay.Client
}

// NewClient builds the SDK client and loads Alipay's public key for
// notification verification. Production is the default; the sandbox gateway
// is selected only when the administrator turned the sandbox on.
func NewClient(cfg Config) (*Client, error) {
	client, err := alipay.New(cfg.AppID, cfg.PrivateKey, !cfg.Sandbox)
	if err != nil {
		return nil, fmt.Errorf("create alipay client: %w", err)
	}
	if err := client.LoadAliPayPublicKey(cfg.AlipayPublicKey); err != nil {
		return nil, fmt.Errorf("load alipay public key: %w", err)
	}
	return &Client{client: client}, nil
}

// Precreate places a 当面付 precreate order and returns the qr_code string.
// The expiry is formatted in Beijing time as the gateway expects.
func (c *Client) Precreate(ctx context.Context, cfg Config, paymentNo string, amountMicros int64, expires time.Time, subject string) (string, error) {
	zone := time.FixedZone("GMT+8", 8*3600)
	param := alipay.TradePreCreate{
		Trade: alipay.Trade{
			Subject:     subject,
			OutTradeNo:  paymentNo,
			TotalAmount: microsToYuan(amountMicros),
			TimeExpire:  expires.In(zone).Format("2006-01-02 15:04:05"),
		},
	}
	param.NotifyURL = cfg.NotifyURL
	rsp, err := c.client.TradePreCreate(ctx, param)
	if err != nil {
		return "", fmt.Errorf("alipay precreate: %w", err)
	}
	if !rsp.IsSuccess() {
		return "", fmt.Errorf("alipay precreate %s: %s", rsp.Error.Code, rsp.Error.SubMsg)
	}
	if rsp.QRCode == "" {
		return "", errors.New("alipay precreate returned no qr_code")
	}
	return rsp.QRCode, nil
}

// ParseNotify verifies the notification signature and decodes the fields the
// completion path checks.
func (c *Client) ParseNotify(ctx context.Context, form url.Values) (*alipay.Notification, error) {
	return c.client.DecodeNotification(ctx, form)
}

// QueryOrder asks the channel for the current state of one order. The status
// poll uses it to compensate for a callback that never arrived.
func (c *Client) QueryOrder(ctx context.Context, paymentNo string) (*alipay.TradeQueryRsp, error) {
	return c.client.TradeQuery(ctx, alipay.TradeQuery{OutTradeNo: paymentNo})
}

// Verify checks that the credentials form a working set: it queries a
// non-existent order, so a signature-authenticated ACQ.TRADE_NOT_EXIST
// answer proves the private key and Alipay public key without creating an
// order.
func (c *Client) Verify(ctx context.Context) error {
	rsp, err := c.client.TradeQuery(ctx, alipay.TradeQuery{
		OutTradeNo: "verify-" + time.Now().Format("20060102150405"),
	})
	if err != nil {
		return fmt.Errorf("alipay verification failed: %w", err)
	}
	if rsp.IsSuccess() {
		// The probe order number never exists; a hit would be strange but the
		// signature chain clearly works.
		return nil
	}
	if rsp.Error.SubCode == "ACQ.TRADE_NOT_EXIST" {
		return nil
	}
	return fmt.Errorf("alipay verification failed: %s", rsp.Error.Error())
}

// microsToYuan renders micro-yuan as the two-decimal yuan string the
// gateway expects.
func microsToYuan(micros int64) string {
	return fmt.Sprintf("%d.%02d", micros/1_000_000, micros%1_000_000/10_000)
}
