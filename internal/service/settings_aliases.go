package service

import "org-portal/internal/service/settings"

// Platform settings, menu permissions and their view shapes.
type (
	SettingsService   = settings.Service
	SettingsView      = settings.SettingsView
	SettingsInput     = settings.SettingsInput
	SecurityView      = settings.SecurityView
	SecurityInput     = settings.SecurityInput
	PasswordView      = settings.PasswordView
	PasswordInput     = settings.PasswordInput
	RegistrationView  = settings.RegistrationView
	RegistrationInput = settings.RegistrationInput
	BrandingView      = settings.BrandingView
	BrandingInput     = settings.BrandingInput
)

var NewSettingsService = settings.New

const (
	MFAPolicyOptional             = settings.MFAPolicyOptional
	MFAPolicyRequiredStaff        = settings.MFAPolicyRequiredStaff
	MFAPolicyRequiredAll          = settings.MFAPolicyRequiredAll
	MaxTrafficRPM                 = settings.MaxTrafficRPM
	MaxTrafficTPM                 = settings.MaxTrafficTPM
	MenuAdminOverview             = settings.MenuAdminOverview
	MenuAdminBranding             = settings.MenuAdminBranding
	MenuAdminPermissions          = settings.MenuAdminPermissions
	MenuAdminModels               = settings.MenuAdminModels
	MenuAdminChannels             = settings.MenuAdminChannels
	MenuAdminRoutes               = settings.MenuAdminRoutes
	MenuAdminScheduling           = settings.MenuAdminScheduling
	MenuAdminTraffic              = settings.MenuAdminTraffic
	MenuAdminOrganizations        = settings.MenuAdminOrganizations
	MenuAdminUsers                = settings.MenuAdminUsers
	MenuAdminRecharges            = settings.MenuAdminRecharges
	MenuAdminAnnouncements        = settings.MenuAdminAnnouncements
	MenuAdminAudit                = settings.MenuAdminAudit
	MenuAdminUsage                = settings.MenuAdminUsage
	MenuAdminSettings             = settings.MenuAdminSettings
	MenuAdminOpsSettings          = settings.MenuAdminOpsSettings
	MenuAdminAnnouncementSettings = settings.MenuAdminAnnouncementSettings
	MenuAdminMonitor              = settings.MenuAdminMonitor
	MenuAdminSystemAlerts         = settings.MenuAdminSystemAlerts
	MenuPersonalOverview          = settings.MenuPersonalOverview
	MenuPersonalTokens            = settings.MenuPersonalTokens
	MenuPersonalUsage             = settings.MenuPersonalUsage
	MenuPersonalOrganizations     = settings.MenuPersonalOrganizations
	MenuPersonalAlerts            = settings.MenuPersonalAlerts
	MenuPersonalTrial             = settings.MenuPersonalTrial
	MenuPersonalWallet            = settings.MenuPersonalWallet
	MenuOrgOverview               = settings.MenuOrgOverview
	MenuOrgQuota                  = settings.MenuOrgQuota
	MenuOrgTraffic                = settings.MenuOrgTraffic
	MenuOrgUsage                  = settings.MenuOrgUsage
	MenuOrgMembers                = settings.MenuOrgMembers
	MenuOrgDepartments            = settings.MenuOrgDepartments
	MenuOrgInvites                = settings.MenuOrgInvites
	MenuOrgTokens                 = settings.MenuOrgTokens
	MenuRoleNormal                = settings.MenuRoleNormal
	MenuRoleOrgAdmin              = settings.MenuRoleOrgAdmin
	MenuRoleOpsAdmin              = settings.MenuRoleOpsAdmin
	MenuRoleAdmin                 = settings.MenuRoleAdmin
)
