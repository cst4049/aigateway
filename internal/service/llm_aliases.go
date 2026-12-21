package service

import "org-portal/internal/service/llm"

// Model gateway: channels, models, routes, tokens, billing, usage and health.
type (
	LLMService             = llm.Service
	AlertService           = llm.AlertService
	AlertRuleInput         = llm.AlertRuleInput
	AlertRuleUpdate        = llm.AlertRuleUpdate
	AlertRuleView          = llm.AlertRuleView
	AlertView              = llm.AlertView
	BYOKCandidate          = llm.BYOKCandidate
	BYOKMatch              = llm.BYOKMatch
	BYOKModelView          = llm.BYOKModelView
	BYOKRouteInput         = llm.BYOKRouteInput
	BYOKSettingsInput      = llm.BYOKSettingsInput
	BYOKSettingTargetInput = llm.BYOKSettingTargetInput
	BYOKModelInput         = llm.BYOKModelInput
	BYOKRouteView          = llm.BYOKRouteView
	BYOKView               = llm.BYOKView
	AdminTrafficView       = llm.AdminTrafficView
	AdminWalletRecordView  = llm.AdminWalletRecordView
	CallTrace              = llm.CallTrace
	CatalogModelView       = llm.CatalogModelView
	CatalogRouteTargetView = llm.CatalogRouteTargetView
	CatalogRouteView       = llm.CatalogRouteView
	ChannelHealthModelView = llm.ChannelHealthModelView
	ChannelHealthView      = llm.ChannelHealthView
	ChannelInput           = llm.ChannelInput
	ChannelModelInput      = llm.ChannelModelInput
	ChannelModelView       = llm.ChannelModelView
	ChannelView            = llm.ChannelView
	ChargePlan             = llm.ChargePlan
	ChatMessage            = llm.ChatMessage
	ChatOptions            = llm.ChatOptions
	ChatResult             = llm.ChatResult
	ChatStreamEmitter      = llm.ChatStreamEmitter
	ChatUsage              = llm.ChatUsage
	HealthPointView        = llm.HealthPointView
	ImageResult            = llm.ImageResult
	MemberQuotaInput       = llm.MemberQuotaInput
	MemberQuotaView        = llm.MemberQuotaView
	MemberTrafficView      = llm.MemberTrafficView
	MemberUsageView        = llm.MemberUsageView
	ModelChannelView       = llm.ModelChannelView
	ModelComparisonInput   = llm.ModelComparisonInput
	ModelComparisonModel   = llm.ModelComparisonModel
	ModelComparisonResult  = llm.ModelComparisonResult
	ModelComparisonRun     = llm.ModelComparisonRun
	ModelHealthView        = llm.ModelHealthView
	ModelInput             = llm.ModelInput
	ModelSchedulingInput   = llm.ModelSchedulingInput
	ModelSchedulingView    = llm.ModelSchedulingView
	ModelUsageView         = llm.ModelUsageView
	ModelView              = llm.ModelView
	OrgQuotaSettingsInput  = llm.OrgQuotaSettingsInput
	OrgQuotaSettingsView   = llm.OrgQuotaSettingsView
	OrgQuotaView           = llm.OrgQuotaView
	OrgTrafficView         = llm.OrgTrafficView
	OrgUsageOverviewView   = llm.OrgUsageOverviewView
	OverviewView           = llm.OverviewView
	RechargeInput          = llm.RechargeInput
	SchedulingChannelInput = llm.SchedulingChannelInput
	SchedulingChannelView  = llm.SchedulingChannelView
	SeriesInput            = llm.SeriesInput
	SeriesView             = llm.SeriesView
	SmartRouteInput        = llm.SmartRouteInput
	SmartRouteTargetInput  = llm.SmartRouteTargetInput
	SmartRouteTargetView   = llm.SmartRouteTargetView
	SmartRouteView         = llm.SmartRouteView
	SystemMonitorView      = llm.SystemMonitorView
	TenantTrafficOption    = llm.TenantTrafficOption
	TenantTrafficView      = llm.TenantTrafficView
	TokenCreatedView       = llm.TokenCreatedView
	TokenInput             = llm.TokenInput
	TokenView              = llm.TokenView
	TrafficDefaultsView    = llm.TrafficDefaultsView
	UsagePayloadView       = llm.UsagePayloadView
	UsagePoint             = llm.UsagePoint
	UsageView              = llm.UsageView
	WalletRecordFilter     = llm.WalletRecordFilter
	WalletRecordView       = llm.WalletRecordView
	WalletView             = llm.WalletView
)

var (
	NewLLMService   = llm.New
	NewAlertService = llm.NewAlertService
)

const (
	MicrosPerCNY             = llm.MicrosPerCNY
	BillingSourceFree        = llm.BillingSourceFree
	BillingSourceOwnChannel  = llm.BillingSourceOwnChannel
	BillingSourceOrgChannel  = llm.BillingSourceOrgChannel
	BillingSourceUserBalance = llm.BillingSourceUserBalance
	BillingSourceMemberQuota = llm.BillingSourceMemberQuota
	BillingSourceUnitQuota   = llm.BillingSourceUnitQuota
	BillingSourceOrgBalance  = llm.BillingSourceOrgBalance
	BillingSourceMixed       = llm.BillingSourceMixed
	BillingSourceBYOK        = llm.BillingSourceBYOK
	CallStatusSuccess        = llm.CallStatusSuccess
	CallStatusError          = llm.CallStatusError
)
