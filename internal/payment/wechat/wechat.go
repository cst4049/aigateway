// Package wechat wraps the official WeChat Pay APIv3 Go SDK for the subset
// the self-service recharge needs: Native prepay, callback verification with
// automatic platform-certificate rotation, and a credential self-check.
package wechat

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/wechatpay-apiv3/wechatpay-go/core"
	"github.com/wechatpay-apiv3/wechatpay-go/core/auth/verifiers"
	"github.com/wechatpay-apiv3/wechatpay-go/core/downloader"
	"github.com/wechatpay-apiv3/wechatpay-go/core/notify"
	"github.com/wechatpay-apiv3/wechatpay-go/core/option"
	"github.com/wechatpay-apiv3/wechatpay-go/services/payments"
	"github.com/wechatpay-apiv3/wechatpay-go/services/payments/native"
	"github.com/wechatpay-apiv3/wechatpay-go/utils"
)

// Config carries the merchant credentials of one WeChat Pay channel.
type Config struct {
	AppID      string
	MchID      string
	SerialNo   string
	PrivateKey string // merchant certificate key, PEM
	APIv3Key   string
	NotifyURL  string
}

// Client owns one SDK client plus the notify handler. The underlying
// certificate downloader keeps the platform certificates fresh on its own.
type Client struct {
	api     *native.NativeApiService
	handler *notify.Handler
	mchID   string
}

// NewClient builds the SDK client with auto cipher (signing, verification and
// platform-certificate auto-download) for the given credentials.
func NewClient(ctx context.Context, cfg Config) (*Client, error) {
	privateKey, err := utils.LoadPrivateKey(cfg.PrivateKey)
	if err != nil {
		return nil, fmt.Errorf("load merchant private key: %w", err)
	}
	opts := []core.ClientOption{
		option.WithWechatPayAutoAuthCipher(cfg.MchID, cfg.SerialNo, privateKey, cfg.APIv3Key),
	}
	client, err := core.NewClient(ctx, opts...)
	if err != nil {
		return nil, fmt.Errorf("create wechat pay client: %w", err)
	}
	handler := notify.NewNotifyHandler(
		cfg.APIv3Key,
		verifiers.NewSHA256WithRSAVerifier(downloader.MgrInstance().GetCertificateVisitor(cfg.MchID)),
	)
	return &Client{
		api:     &native.NativeApiService{Client: client},
		handler: handler,
		mchID:   cfg.MchID,
	}, nil
}

// NativeOrder places a Native order and returns the code_url the frontend
// renders as a QR code.
func (c *Client) NativeOrder(ctx context.Context, cfg Config, paymentNo string, amountFen int64, expires time.Time, description string) (string, error) {
	resp, _, err := c.api.Prepay(ctx, native.PrepayRequest{
		Appid:       core.String(cfg.AppID),
		Mchid:       core.String(cfg.MchID),
		Description: core.String(description),
		OutTradeNo:  core.String(paymentNo),
		TimeExpire:  core.Time(expires),
		NotifyUrl:   core.String(cfg.NotifyURL),
		Amount:      &native.Amount{Total: core.Int64(amountFen), Currency: core.String("CNY")},
	})
	if err != nil {
		return "", fmt.Errorf("wechat native prepay: %w", err)
	}
	if resp.CodeUrl == nil || *resp.CodeUrl == "" {
		return "", errors.New("wechat native prepay returned no code_url")
	}
	return *resp.CodeUrl, nil
}

// QueryOrder returns the channel-side state of one order.
func (c *Client) QueryOrder(ctx context.Context, paymentNo string) (*payments.Transaction, *core.APIResult, error) {
	return c.api.QueryOrderByOutTradeNo(ctx, native.QueryOrderByOutTradeNoRequest{
		OutTradeNo: core.String(paymentNo),
		Mchid:      core.String(c.mchID),
	})
}

// ParseNotify verifies the callback signature against the platform
// certificates and decrypts the resource into transaction. The raw body and
// the Wechatpay-* headers are consumed unmodified.
func (c *Client) ParseNotify(ctx context.Context, headers http.Header, body []byte, transaction *payments.Transaction) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, "", bytes.NewReader(body))
	if err != nil {
		return err
	}
	request.Header = headers
	_, err = c.handler.ParseNotifyRequest(ctx, request, transaction)
	return err
}

// Verify checks that the credentials form a working set: it queries a
// non-existent order, so a signature-authenticated ORDER_NOT_EXIST answer
// proves the private key, serial and APIv3 key without creating an order.
func (c *Client) Verify(ctx context.Context) error {
	_, _, err := c.QueryOrder(ctx, "verify-"+time.Now().Format("20060102150405"))
	if err == nil {
		// The probe order number never exists; a hit would be strange but the
		// signature chain clearly works.
		return nil
	}
	var apiErr *core.APIError
	if errors.As(err, &apiErr) && apiErr.Code == "ORDER_NOT_EXIST" {
		return nil
	}
	return fmt.Errorf("wechat pay verification failed: %w", err)
}
