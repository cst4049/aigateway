package service

import "org-portal/internal/service/payment"

// Self-service recharge: configuration, payment orders and wallet credit.
type (
	PaymentService           = payment.Service
	PaymentConfig            = payment.PaymentConfig
	RechargeOptionsView      = payment.RechargeOptionsView
	RechargeOrderView        = payment.RechargeOrderView
	CreateRechargeOrderInput = payment.CreateRechargeOrderInput
)

var NewPaymentService = payment.New
