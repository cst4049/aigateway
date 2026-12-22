package service_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	portalapi "org-portal/internal/api"
	"org-portal/internal/config"
	"org-portal/internal/db"
	"org-portal/internal/model"
	"org-portal/internal/security"
	"org-portal/internal/service"

	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

var testMeta = service.RequestMeta{IP: "127.0.0.1", UserAgent: "org-portal-tests"}

type sentMail struct {
	to      string
	subject string
	body    string
}

// recordingMailer captures outgoing mail so tests can assert on delivery
// without a live SMTP server.
type recordingMailer struct {
	mu         sync.Mutex
	configured bool
	sent       []sentMail
}

func (m *recordingMailer) SMTPConfigured() bool { return m.configured }

func (m *recordingMailer) SendMail(to, subject, body string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sent = append(m.sent, sentMail{to: to, subject: subject, body: body})
	return nil
}

func (m *recordingMailer) messages() []sentMail {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]sentMail(nil), m.sent...)
}

type env struct {
	db            *gorm.DB
	auth          *service.AuthService
	orgs          *service.OrgService
	admin         *service.AdminService
	apps          *service.ApplicationService
	audit         *service.AuditService
	settings      *service.SettingsService
	llm           *service.LLMService
	announcements *service.AnnouncementService
	notify        *service.NotificationService
	mailer        *recordingMailer
	platformAdmin *model.User
	config        config.Config
}

// setupEnv requires ORG_PORTAL_TEST_DATABASE_URL and wipes the public schema.
// Integration tests never run against the development database by default.
func setupEnv(t *testing.T) *env {
	t.Helper()
	url := os.Getenv("ORG_PORTAL_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set ORG_PORTAL_TEST_DATABASE_URL to run PostgreSQL integration tests")
	}
	gdb, err := db.Open(url, true)
	if err != nil {
		t.Fatalf("open test database: %v", err)
	}
	if err := gdb.Exec("DROP SCHEMA public CASCADE").Error; err != nil {
		t.Fatalf("drop test schema: %v", err)
	}
	if err := gdb.Exec("CREATE SCHEMA public").Error; err != nil {
		t.Fatalf("create test schema: %v", err)
	}
	if err := db.Migrate(gdb); err != nil {
		t.Fatalf("migrate test database: %v", err)
	}
	cfg := config.Config{
		AdminUsername:      "admin",
		AdminPassword:      "AdminPass123!",
		MaxOrgsPerUser:     3,
		SessionIdleTTL:     24 * time.Hour,
		SessionAbsoluteTTL: 7 * 24 * time.Hour,
	}
	audit := service.NewAuditService(gdb)
	settings := service.NewSettingsService(gdb, audit, cfg.MaxOrgsPerUser, cfg.TrialDailyLimit, cfg.ChatRPM, false, cfg.SessionIdleTTL, cfg.SessionAbsoluteTTL, time.Minute)
	notify := service.NewNotificationService(gdb, audit, []byte("test-encryption-key-32bytes!"))
	mailer := &recordingMailer{}
	auth := service.NewAuthService(gdb, cfg, audit, settings, mailer)
	if err := auth.EnsureBootstrapAdmin(); err != nil {
		t.Fatalf("bootstrap admin: %v", err)
	}
	var platformAdmin model.User
	if err := gdb.Where("username = ?", "admin").First(&platformAdmin).Error; err != nil {
		t.Fatalf("load platform admin: %v", err)
	}
	orgs := service.NewOrgService(gdb, audit, settings)
	return &env{
		db:            gdb,
		auth:          auth,
		orgs:          orgs,
		admin:         service.NewAdminService(gdb, audit, settings, mailer),
		apps:          service.NewApplicationService(gdb, audit, settings),
		audit:         audit,
		settings:      settings,
		llm:           service.NewLLMService(gdb, audit, orgs, settings, []byte("test-secret"), 10*time.Second, 7.2),
		announcements: service.NewAnnouncementService(gdb, audit),
		notify:        notify,
		mailer:        mailer,
		platformAdmin: &platformAdmin,
		config:        cfg,
	}
}

func (e *env) register(t *testing.T, username string) *model.User {
	t.Helper()
	user, err := e.auth.Register(username, username, username+"@example.com", "Password123!", testMeta)
	if err != nil {
		t.Fatalf("register %s: %v", username, err)
	}
	return user
}

func requireCode(t *testing.T, err error, code string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected error %q, got nil", code)
	}
	var serviceErr *service.Error
	if !errors.As(err, &serviceErr) {
		t.Fatalf("expected *service.Error %q, got %T: %v", code, err, err)
	}
	if serviceErr.Code != code {
		t.Fatalf("expected error code %q, got %q (%v)", code, serviceErr.Code, err)
	}
}

// linkModels configures which catalog models a channel serves. Channels own
// the relation, so tests link models from the channel side.
func linkModels(t *testing.T, e *env, channel *service.ChannelView, modelIDs ...int64) {
	t.Helper()
	enabled := channel.ProbeEnabled
	updated, err := e.llm.UpdateChannel(e.platformAdmin, channel.ID, service.ChannelInput{
		Name:         channel.Name,
		DisplayName:  channel.DisplayName,
		Description:  channel.Description,
		Provider:     channel.Provider,
		Protocol:     channel.Protocol,
		BaseURL:      channel.BaseURL,
		Status:       channel.Status,
		ProbeEnabled: &enabled,
		Models:       append([]int64{}, modelIDs...),
	}, testMeta)
	require.NoError(t, err)
	*channel = *updated
}

func TestInviteJoinOwnershipAndLimits(t *testing.T) {
	e := setupEnv(t)
	owner := e.register(t, "owner")
	member1 := e.register(t, "member1")
	member2 := e.register(t, "member2")
	outsider := e.register(t, "outsider")

	org, err := e.admin.CreateOrganization(e.platformAdmin, "Acme Corp", "", owner.ID, testMeta)
	if err != nil {
		t.Fatalf("create organization: %v", err)
	}
	if _, member, err := e.orgs.Access(owner.ID, org.ID); err != nil || member.Role != model.OrgRoleOwner {
		t.Fatalf("owner membership not created: role=%v err=%v", memberRole(member), err)
	}
	if _, _, err := e.orgs.Access(outsider.ID, org.ID); err != nil {
		requireCode(t, err, "not_org_member")
	}

	invite, code, err := e.orgs.CreateInvite(owner, org.ID, nil, 5, 24, testMeta)
	if err != nil {
		t.Fatalf("create invite: %v", err)
	}
	if invite.CodePrefix == "" || code == "" {
		t.Fatal("invite code and prefix must be returned")
	}

	if membership, err := e.orgs.JoinByCode(member1, code, testMeta); err != nil || membership.Role != model.OrgRoleMember {
		t.Fatalf("member1 join: %v", err)
	}
	if _, err := e.orgs.JoinByCode(member1, code, testMeta); err != nil {
		requireCode(t, err, "already_org_member")
	}
	_ = member2

	requireCode(t, e.orgs.SetMemberRole(member1, org.ID, member1.ID, model.OrgRoleAdmin, testMeta), "forbidden")
	if err := e.orgs.SetMemberRole(owner, org.ID, member1.ID, model.OrgRoleAdmin, testMeta); err != nil {
		t.Fatalf("owner promote: %v", err)
	}
	requireCode(t, e.orgs.Leave(owner, org.ID, testMeta), "last_owner")

	if err := e.orgs.TransferOwner(owner, org.ID, member1.ID, testMeta); err != nil {
		t.Fatalf("transfer owner: %v", err)
	}
	var refreshed model.Organization
	if err := e.db.First(&refreshed, org.ID).Error; err != nil {
		t.Fatal(err)
	}
	if refreshed.OwnerUserID != member1.ID {
		t.Fatalf("owner_user_id = %d, want %d", refreshed.OwnerUserID, member1.ID)
	}
	if _, oldMember, err := e.orgs.Access(owner.ID, org.ID); err != nil || oldMember.Role != model.OrgRoleAdmin {
		t.Fatalf("former owner must remain admin: role=%v err=%v", memberRole(oldMember), err)
	}
	requireCode(t, e.orgs.Leave(member1, org.ID, testMeta), "last_owner")

	// A user at the membership cap cannot join or be assigned another organization.
	limited := e.register(t, "limited")
	for i := 1; i <= 3; i++ {
		if _, err := e.admin.CreateOrganization(e.platformAdmin, fmt.Sprintf("Limited Org %d", i), "", limited.ID, testMeta); err != nil {
			t.Fatalf("create org %d for limited user: %v", i, err)
		}
	}
	_, err = e.orgs.JoinByCode(limited, code, testMeta)
	requireCode(t, err, "max_orgs_reached")
	_, err = e.admin.CreateOrganization(e.platformAdmin, "Limited Org 4", "", limited.ID, testMeta)
	requireCode(t, err, "owner_max_orgs")
}

func TestApplicationApprovalCreatesOwner(t *testing.T) {
	e := setupEnv(t)
	applicant := e.register(t, "applicant")

	application, err := e.apps.Create(applicant, "Beta Labs", "Second team", testMeta)
	if err != nil {
		t.Fatalf("create application: %v", err)
	}
	if application.Status != model.ApplicationStatusPending {
		t.Fatalf("application status = %q, want pending", application.Status)
	}
	_, err = e.apps.Create(applicant, "Gamma Labs", "", testMeta)
	requireCode(t, err, "application_pending")

	if _, _, err := e.apps.ListForReview(applicant, "pending", 1, 20); err != nil {
		requireCode(t, err, "forbidden")
	}
	reviewed, err := e.apps.Review(e.platformAdmin, application.ID, true, "approved", testMeta)
	if err != nil {
		t.Fatalf("approve application: %v", err)
	}
	if reviewed.Status != model.ApplicationStatusApproved || reviewed.OrganizationID == nil {
		t.Fatalf("unexpected reviewed application: %+v", reviewed)
	}
	if _, member, err := e.orgs.Access(applicant.ID, *reviewed.OrganizationID); err != nil || member.Role != model.OrgRoleOwner {
		t.Fatalf("applicant must become owner: role=%v err=%v", memberRole(member), err)
	}
	if _, err := e.apps.Review(e.platformAdmin, application.ID, true, "again", testMeta); err != nil {
		requireCode(t, err, "application_closed")
	}
}

func TestLoginSessionRotationAndRevocation(t *testing.T) {
	e := setupEnv(t)
	user := e.register(t, "sessionuser")

	requireCode(t, func() error {
		_, err := e.auth.Login("sessionuser", "wrong-password", testMeta)
		return err
	}(), "invalid_credentials")

	loggedIn, err := e.auth.Login("sessionuser", "Password123!", testMeta)
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	raw, _, err := e.auth.CreateSession(loggedIn, testMeta)
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	if _, _, err := e.auth.ResolveSession(raw); err != nil {
		t.Fatalf("resolve session: %v", err)
	}

	updated, newRaw, _, err := e.auth.ChangePassword(loggedIn, "Password123!", "Password456!", testMeta)
	if err != nil {
		t.Fatalf("change password: %v", err)
	}
	if updated.MustChangePassword {
		t.Fatal("must_change_password must be cleared")
	}
	if _, _, err := e.auth.ResolveSession(raw); err != nil {
		requireCode(t, err, "session_expired")
	}
	if _, _, err := e.auth.ResolveSession(newRaw); err != nil {
		t.Fatalf("new session must resolve: %v", err)
	}
	if _, _, _, err := e.auth.ChangePassword(updated, "Password456!", "Password456!", testMeta); err != nil {
		requireCode(t, err, "password_reused")
	}

	if err := e.admin.SetUserStatus(e.platformAdmin, user.ID, model.UserStatusDisabled, testMeta); err != nil {
		t.Fatalf("disable user: %v", err)
	}
	if _, _, err := e.auth.ResolveSession(newRaw); err != nil {
		requireCode(t, err, "session_expired")
	}
}

func TestLoginSecuritySettingsChangeSessionsAndPolicy(t *testing.T) {
	e := setupEnv(t)
	user := e.register(t, "securityuser")
	raw, _, err := e.auth.CreateSession(user, testMeta)
	require.NoError(t, err)

	requireCode(t, func() error {
		_, err := e.settings.UpdateSecurity(user, service.SecurityInput{
			SessionIdleMinutes:   30,
			SessionAbsoluteHours: 2,
		}, testMeta)
		return err
	}(), "forbidden")

	view, err := e.settings.UpdateSecurity(e.platformAdmin, service.SecurityInput{
		SessionIdleMinutes:   60,
		SessionAbsoluteHours: 24,
	}, testMeta)
	require.NoError(t, err)
	require.Equal(t, 60, view.SessionIdleMinutes)
	require.Equal(t, 24, view.SessionAbsoluteHours)
	require.Equal(t, time.Hour, e.settings.SessionIdleTTL())
	require.Equal(t, 24*time.Hour, e.settings.SessionAbsoluteTTL())

	// A shortened absolute lifetime retires a session created under the old
	// setting even though its stored expiry is still in the future.
	require.NoError(t, e.db.Model(&model.Session{}).Where("user_id = ?", user.ID).
		Updates(map[string]any{"created_at": time.Now().Add(-25 * time.Hour), "last_seen_at": time.Now()}).Error)
	_, _, err = e.auth.ResolveSession(raw)
	requireCode(t, err, "session_expired")

	raw, _, err = e.auth.CreateSession(user, testMeta)
	require.NoError(t, err)
	require.NoError(t, e.db.Model(&model.Session{}).Where("user_id = ?", user.ID).
		Update("last_seen_at", time.Now().Add(-61*time.Minute)).Error)
	_, _, err = e.auth.ResolveSession(raw)
	requireCode(t, err, "session_expired")

	_, err = e.settings.UpdateSecurity(e.platformAdmin, service.SecurityInput{
		SessionIdleMinutes:   90,
		SessionAbsoluteHours: 1,
	}, testMeta)
	requireCode(t, err, "invalid_session_idle")
}

func memberRole(member *model.OrganizationMember) any {
	if member == nil {
		return nil
	}
	return member.Role
}

func TestAdminCreateUser(t *testing.T) {
	e := setupEnv(t)

	adminUser, err := e.auth.Register("deptadmin", "Dept Admin", "deptadmin@example.com", "Password123!", testMeta)
	require.NoError(t, err)
	require.NoError(t, e.admin.SetUserRole(e.platformAdmin, adminUser.ID, model.RoleAdmin, testMeta))
	require.NoError(t, e.db.First(adminUser, adminUser.ID).Error)
	require.Equal(t, model.RoleAdmin, adminUser.Role)

	t.Run("create user with defaults", func(t *testing.T) {
		view, err := e.admin.CreateUser(e.platformAdmin, "NewUser", "", "new.user@example.com", "InitPass123!", "", testMeta)
		require.NoError(t, err)
		require.NotZero(t, view.ID)
		require.Equal(t, "newuser", view.Username)
		require.Equal(t, "newuser", view.DisplayName, "display name defaults to username")
		require.Equal(t, model.RoleNormal, view.Role)
		require.Equal(t, model.UserStatusActive, view.Status)
		require.True(t, view.MustChangePassword)
		require.Zero(t, view.OrganizationCount)

		created, err := e.auth.Login("newuser", "InitPass123!", testMeta)
		require.NoError(t, err)
		require.True(t, created.MustChangePassword, "admin-created accounts must change password on first login")

		var entry model.AuditLog
		require.NoError(t, e.db.Where("action = ? AND metadata::jsonb->>'username' = ?", "admin.user_create", "newuser").First(&entry).Error)
		require.NotContains(t, entry.Metadata, "InitPass123!", "passwords must never be written to the audit log")
		require.Contains(t, entry.Metadata, "newuser")
	})

	t.Run("rejects duplicate username and email", func(t *testing.T) {
		_, err := e.admin.CreateUser(e.platformAdmin, "newuser", "", "", "InitPass123!", "", testMeta)
		requireCode(t, err, "username_taken")
		_, err = e.admin.CreateUser(e.platformAdmin, "anotheruser", "", "new.user@example.com", "InitPass123!", "", testMeta)
		requireCode(t, err, "email_taken")
	})

	t.Run("rejects invalid input", func(t *testing.T) {
		_, err := e.admin.CreateUser(e.platformAdmin, "ab", "", "", "InitPass123!", "", testMeta)
		requireCode(t, err, "invalid_username")
		_, err = e.admin.CreateUser(e.platformAdmin, "shortpass", "", "", "short", "", testMeta)
		requireCode(t, err, "invalid_password")
		_, err = e.admin.CreateUser(e.platformAdmin, "badrole", "", "", "InitPass123!", "root", testMeta)
		requireCode(t, err, "invalid_role")
	})

	t.Run("platform admin can create another admin", func(t *testing.T) {
		view, err := e.admin.CreateUser(adminUser, "otheradmin", "", "", "InitPass123!", model.RoleAdmin, testMeta)
		require.NoError(t, err)
		require.Equal(t, model.RoleAdmin, view.Role)
	})

	t.Run("operations admin can create same-level staff", func(t *testing.T) {
		ops, err := e.auth.Register("opscreator", "Ops Creator", "opscreator@example.com", "Password123!", testMeta)
		require.NoError(t, err)
		require.NoError(t, e.admin.SetUserRole(e.platformAdmin, ops.ID, model.RoleOpsAdmin, testMeta))
		require.NoError(t, e.db.First(ops, ops.ID).Error)

		_, err = e.admin.CreateUser(ops, "rootmade", "", "", "InitPass123!", model.RoleAdmin, testMeta)
		requireCode(t, err, "forbidden")
		view, err := e.admin.CreateUser(ops, "otherops", "", "", "InitPass123!", model.RoleOpsAdmin, testMeta)
		require.NoError(t, err)
		require.Equal(t, model.RoleOpsAdmin, view.Role)
		tenant, err := e.admin.CreateUser(ops, "tenantmade", "", "", "InitPass123!", model.RoleNormal, testMeta)
		require.NoError(t, err)
		require.Equal(t, model.RoleNormal, tenant.Role)
	})

	t.Run("regular user cannot create users", func(t *testing.T) {
		member := e.register(t, "plainmember")
		_, err := e.admin.CreateUser(member, "sneaky", "", "", "InitPass123!", "", testMeta)
		requireCode(t, err, "forbidden")
	})
}

// Audit rows describe the actor's organization context only when the action
// happened inside that organization's space. Platform-level operations on an
// organization leave the organization and department fields empty.
func TestAuditLogRecordsActorOrganizationContext(t *testing.T) {
	e := setupEnv(t)
	owner := e.register(t, "auditowner")
	unitAdmin := e.register(t, "auditunitadmin")
	org, err := e.admin.CreateOrganization(e.platformAdmin, "Audit Context Org", "", owner.ID, testMeta)
	require.NoError(t, err)
	unit, err := e.orgs.CreateUnit(owner, org.ID, 0, "Research", testMeta)
	require.NoError(t, err)
	require.NoError(t, e.admin.AddMember(e.platformAdmin, org.ID, unitAdmin.ID, model.OrgRoleAdmin, &unit.ID, testMeta))

	// The platform administrator is not a member, so a platform-level action on
	// the organization records no organization or department context.
	_, err = e.llm.AdjustOrgBalance(e.platformAdmin, org.ID, service.MicrosPerCNY, "top-up", testMeta)
	require.NoError(t, err)
	var platformEntry model.AuditLog
	require.NoError(t, e.db.Where("action = ?", "admin.org_balance_adjust").First(&platformEntry).Error)
	require.Nil(t, platformEntry.OrganizationID)
	require.Empty(t, platformEntry.OrganizationName)
	require.Nil(t, platformEntry.UnitID)
	require.Empty(t, platformEntry.UnitName)
	require.Equal(t, model.RoleAdmin, platformEntry.ActorRole)
	require.Equal(t, e.platformAdmin.DisplayName, platformEntry.ActorDisplayName)

	// A member acting inside the organization space records the organization,
	// the actor's department and the actor's organization role.
	renamed, err := e.orgs.RenameUnit(unitAdmin, org.ID, unit.ID, "Research Lab", testMeta)
	require.NoError(t, err)
	var orgEntry model.AuditLog
	require.NoError(t, e.db.Where("action = ?", "org.unit_rename").First(&orgEntry).Error)
	require.NotNil(t, orgEntry.OrganizationID)
	require.Equal(t, org.ID, *orgEntry.OrganizationID)
	require.Equal(t, org.Name, orgEntry.OrganizationName)
	require.NotNil(t, orgEntry.UnitID)
	require.Equal(t, unit.ID, *orgEntry.UnitID)
	require.Equal(t, renamed.Path, orgEntry.UnitName)
	require.Equal(t, model.OrgRoleAdmin, orgEntry.ActorRole)
	require.Equal(t, unitAdmin.DisplayName, orgEntry.ActorDisplayName)
}

func TestLLMPlatformChannelsAndTokens(t *testing.T) {
	e := setupEnv(t)
	owner := e.register(t, "llmowner")
	member := e.register(t, "llmmember")
	outsider := e.register(t, "llmoutsider")

	orgA, err := e.admin.CreateOrganization(e.platformAdmin, "LLM Org A", "", owner.ID, testMeta)
	require.NoError(t, err)
	_, err = e.admin.CreateOrganization(e.platformAdmin, "LLM Org B", "", outsider.ID, testMeta)
	require.NoError(t, err)
	require.NoError(t, e.admin.AddMember(e.platformAdmin, orgA.ID, member.ID, model.OrgRoleMember, nil, testMeta))

	var gotAuth, gotModel string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		body, readErr := io.ReadAll(r.Body)
		require.NoError(t, readErr)
		var payload struct {
			Model  string `json:"model"`
			Stream bool   `json:"stream"`
		}
		require.NoError(t, json.Unmarshal(body, &payload))
		require.False(t, payload.Stream)
		gotModel = payload.Model
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"model":"platform-model","choices":[{"message":{"role":"assistant","content":"pong"}}],"usage":{"prompt_tokens":3,"completion_tokens":1,"total_tokens":4}}`)
	}))
	defer upstream.Close()

	tenantInput := service.ChannelInput{
		Name: "Tenant Upstream", Provider: "openai", BaseURL: upstream.URL, APIKey: "sk-tenant", Status: "active",
	}
	_, err = e.llm.CreateChannel(owner, tenantInput, testMeta)
	requireCode(t, err, "forbidden")
	_, err = e.llm.CreateChannel(member, tenantInput, testMeta)
	requireCode(t, err, "forbidden")
	_, err = e.llm.ListChannels(owner)
	requireCode(t, err, "forbidden")
	_, err = e.llm.ListModels(member)
	requireCode(t, err, "forbidden")

	platformChannel, err := e.llm.CreateChannel(e.platformAdmin, service.ChannelInput{
		Name: "Platform Upstream", Provider: "openai", BaseURL: upstream.URL, APIKey: "sk-platform", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	require.Equal(t, model.ResourceScopePlatform, platformChannel.Scope)
	platformModel, err := e.llm.CreateModel(e.platformAdmin, service.ModelInput{
		Name: "platform-model", DisplayName: "Platform Model",
		InputPrice: 2, OutputPrice: 4, Currency: "USD", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	linkModels(t, e, platformChannel, platformModel.ID)

	var storedChannel model.Channel
	require.NoError(t, e.db.First(&storedChannel, platformChannel.ID).Error)

	// Rows left over from the removed tenant and personal configuration must
	// never reach the catalog or token routing.
	legacyOrgChannel := model.Channel{
		Scope: model.ResourceScopeOrg, OrganizationID: orgA.ID, Name: "Legacy org channel",
		NameKey: "legacy org channel", Provider: "openai", BaseURL: upstream.URL,
		APIKeyEncrypted: storedChannel.APIKeyEncrypted, APIKeySuffix: "org", Status: model.ResourceStatusActive,
	}
	require.NoError(t, e.db.Create(&legacyOrgChannel).Error)
	legacyOrgModel := model.Model{
		Scope: model.ResourceScopeOrg, OrganizationID: orgA.ID,
		Name: "legacy-org-model", NameKey: "legacy-org-model", DisplayName: "Legacy Org Model",
		Currency: "CNY", Status: model.ResourceStatusActive,
	}
	require.NoError(t, e.db.Create(&legacyOrgModel).Error)
	legacyUserChannel := model.Channel{
		Scope: model.ResourceScopeUser, OwnerUserID: member.ID, Name: "Legacy personal channel",
		NameKey: "legacy personal channel", Provider: "openai", BaseURL: upstream.URL,
		APIKeyEncrypted: storedChannel.APIKeyEncrypted, APIKeySuffix: "user", Status: model.ResourceStatusActive,
	}
	require.NoError(t, e.db.Create(&legacyUserChannel).Error)
	legacyUserModel := model.Model{
		Scope: model.ResourceScopeUser, OwnerUserID: member.ID,
		Name: "legacy-user-model", NameKey: "legacy-user-model", DisplayName: "Legacy User Model",
		Currency: "CNY", Status: model.ResourceStatusActive,
	}
	require.NoError(t, e.db.Create(&legacyUserModel).Error)

	catalog, err := e.llm.ListCatalog()
	require.NoError(t, err)
	require.Len(t, catalog, 1)
	require.Equal(t, platformModel.ID, catalog[0].ID)
	require.Equal(t, model.ResourceScopePlatform, catalog[0].Scope)

	trialModels, err := e.llm.ListTrialModels()
	require.NoError(t, err)
	require.Len(t, trialModels, 1)
	require.Equal(t, platformModel.ID, trialModels[0].ID)

	channels, err := e.llm.ListChannels(e.platformAdmin)
	require.NoError(t, err)
	require.Len(t, channels, 1)
	require.Equal(t, platformChannel.ID, channels[0].ID)
	models, err := e.llm.ListModels(e.platformAdmin)
	require.NoError(t, err)
	require.Len(t, models, 1)
	require.Equal(t, platformModel.ID, models[0].ID)

	_, _, _, err = e.llm.CatalogModel(legacyOrgModel.ID)
	requireCode(t, err, "model_not_found")
	_, _, _, err = e.llm.CatalogModel(legacyUserModel.ID)
	requireCode(t, err, "model_not_found")

	err = e.llm.DeleteChannel(e.platformAdmin, platformChannel.ID, testMeta)
	require.NoError(t, err)
	// Recreate the channel so the token-routing assertions below keep a live
	// upstream. Deleting a serving channel no longer blocks, so this test
	// proves the model relation is cleaned up instead.
	platformChannel, err = e.llm.CreateChannel(e.platformAdmin, service.ChannelInput{
		Name: "Platform Upstream", Provider: "openai", BaseURL: upstream.URL, APIKey: "sk-platform", Status: "active",
		Models: []int64{platformModel.ID},
	}, testMeta)
	require.NoError(t, err)

	var auditEntry model.AuditLog
	require.NoError(t, e.db.Where("action = ? AND metadata::jsonb->>'name' = ?", "channel.create", "Platform Upstream").First(&auditEntry).Error)
	require.NotContains(t, auditEntry.Metadata, "sk-platform", "upstream API keys must never be written to the audit log")

	created, err := e.llm.CreateToken(owner, orgA.ID, service.TokenInput{Name: "Tenant key", RPM: 5}, testMeta)
	require.NoError(t, err)
	require.NotEmpty(t, created.Key)
	require.NotContains(t, created.Token.KeyPrefix, created.Key)
	require.Equal(t, orgA.ID, created.Token.OrganizationID, "organization tokens record their organization")
	require.Equal(t, owner.ID, created.Token.UserID, "organization tokens record their creator")
	require.Equal(t, owner.Username, created.Token.UserName)
	require.Zero(t, created.Token.UnitID, "a creator without a department records no unit")

	var storedCreated model.APIToken
	require.NoError(t, e.db.First(&storedCreated, created.Token.ID).Error)
	require.NotEmpty(t, storedCreated.KeyEncrypted, "the raw key is kept encrypted for list display")
	require.NotContains(t, storedCreated.KeyEncrypted, created.Key)
	require.NotEqual(t, created.Key, storedCreated.KeyEncrypted)
	var tokenAudit model.AuditLog
	require.NoError(t, e.db.Where("action = ? AND metadata::jsonb->>'name' = ?", "token.create", "Tenant key").First(&tokenAudit).Error)
	require.NotContains(t, tokenAudit.Metadata, created.Key, "raw API keys must never be written to the audit log")

	orgTokens, err := e.llm.ListOrgTokens(owner, orgA.ID, false)
	require.NoError(t, err)
	listed := false
	for _, view := range orgTokens {
		if view.ID == created.Token.ID {
			require.Equal(t, created.Key, view.Key, "listing returns the original key")
			require.Equal(t, created.Token.KeyPrefix, view.KeyPrefix)
			listed = true
		}
	}
	require.True(t, listed)

	// Keys stored before encrypted key storage cannot be recovered; listing
	// reports an empty key instead of failing.
	legacyToken := model.APIToken{
		OrganizationID: orgA.ID,
		UserID:         owner.ID,
		Name:           "Legacy key",
		KeyHash:        "legacy-list-key-hash",
		KeyPrefix:      "sk-legacy11",
		Status:         model.TokenStatusActive,
	}
	require.NoError(t, e.db.Create(&legacyToken).Error)
	orgTokens, err = e.llm.ListOrgTokens(owner, orgA.ID, false)
	require.NoError(t, err)
	legacyListed := false
	for _, view := range orgTokens {
		if view.ID == legacyToken.ID {
			require.Empty(t, view.Key)
			legacyListed = true
		}
	}
	require.True(t, legacyListed)
	require.NoError(t, e.db.Delete(&legacyToken).Error)

	resolved, err := e.llm.ResolveToken(created.Key)
	require.NoError(t, err)
	_, _, err = e.llm.ResolveTokenModel(resolved, "legacy-org-model")
	requireCode(t, err, "model_not_found")
	item, channel, err := e.llm.ResolveTokenModel(resolved, "platform-model")
	require.NoError(t, err)
	require.Equal(t, platformModel.ID, item.ID)
	require.Equal(t, platformChannel.ID, channel.ID)

	personalToken, err := e.llm.CreateUserToken(member, service.TokenInput{Name: "Personal key"}, testMeta)
	require.NoError(t, err)
	personalTokens, err := e.llm.ListUserTokens(member)
	require.NoError(t, err)
	personalListed := false
	for _, view := range personalTokens {
		if view.ID == personalToken.Token.ID {
			require.Equal(t, personalToken.Key, view.Key)
			personalListed = true
		}
	}
	require.True(t, personalListed)
	personalResolved, err := e.llm.ResolveToken(personalToken.Key)
	require.NoError(t, err)
	_, _, err = e.llm.ResolveTokenModel(personalResolved, "legacy-user-model")
	requireCode(t, err, "model_not_found")
	_, _, _, err = e.llm.TrialModelForToken(personalResolved, legacyUserModel.ID)
	requireCode(t, err, "model_not_found")
	_, _, _, err = e.llm.TrialModelForToken(personalResolved, platformModel.ID)
	require.NoError(t, err)

	restricted, err := e.llm.CreateToken(owner, orgA.ID, service.TokenInput{
		Name: "Other model only", AllowedModels: []string{"other-model"},
	}, testMeta)
	require.NoError(t, err)
	restrictedResolved, err := e.llm.ResolveToken(restricted.Key)
	require.NoError(t, err)
	_, _, err = e.llm.ResolveTokenModel(restrictedResolved, "platform-model")
	requireCode(t, err, "model_not_found")
	_, _, _, err = e.llm.TrialModelForToken(restrictedResolved, platformModel.ID)
	requireCode(t, err, "model_not_found")

	// Disabling keeps the token row but blocks calls until it is enabled again.
	disabled, err := e.llm.SetTokenStatus(owner, orgA.ID, created.Token.ID, true, testMeta)
	require.NoError(t, err)
	require.Equal(t, model.TokenStatusDisabled, disabled.Status)
	_, err = e.llm.ResolveToken(created.Key)
	requireCode(t, err, "invalid_token")
	enabled, err := e.llm.SetTokenStatus(owner, orgA.ID, created.Token.ID, false, testMeta)
	require.NoError(t, err)
	require.Equal(t, model.TokenStatusActive, enabled.Status)
	_, err = e.llm.ResolveToken(created.Key)
	require.NoError(t, err)

	// Deleting removes the token permanently; the key stops resolving and the
	// row is gone.
	throwaway, err := e.llm.CreateToken(owner, orgA.ID, service.TokenInput{Name: "Delete me"}, testMeta)
	require.NoError(t, err)
	require.NoError(t, e.llm.DeleteToken(owner, orgA.ID, throwaway.Token.ID, testMeta))
	_, err = e.llm.ResolveToken(throwaway.Key)
	requireCode(t, err, "invalid_token")
	var deletedCount int64
	require.NoError(t, e.db.Model(&model.APIToken{}).Where("id = ?", throwaway.Token.ID).Count(&deletedCount).Error)
	require.Zero(t, deletedCount)

	result, err := e.llm.Chat(context.Background(), channel, item, []service.ChatMessage{{Role: "user", Content: "ping"}}, 64, service.ChatOptions{})
	require.NoError(t, err)
	require.Equal(t, "pong", result.Content)
	require.Equal(t, 4, result.Usage.TotalTokens)
	require.Equal(t, "Bearer sk-platform", gotAuth)
	require.Equal(t, "platform-model", gotModel)

	require.NoError(t, e.llm.DeleteToken(owner, orgA.ID, created.Token.ID, testMeta))
	_, err = e.llm.ResolveToken(created.Key)
	requireCode(t, err, "invalid_token")
}

// TestModelChannelLinksAndUniqueness covers the catalog with channel-owned
// links: a model name is global to its scope, a channel can serve many models,
// and models exist independently of the channels that serve them.
func TestModelChannelLinksAndUniqueness(t *testing.T) {
	e := setupEnv(t)

	var gotAuth string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"model":"gpt-test","choices":[{"message":{"role":"assistant","content":"pong"}}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`)
	}))
	defer upstream.Close()

	primary, err := e.llm.CreateChannel(e.platformAdmin, service.ChannelInput{
		Name: "primary", DisplayName: "Primary upstream", Provider: "openai", BaseURL: upstream.URL,
		APIKey: "sk-primary", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	backup, err := e.llm.CreateChannel(e.platformAdmin, service.ChannelInput{
		Name: "backup", DisplayName: "Backup upstream", Provider: "openai", BaseURL: upstream.URL,
		APIKey: "sk-backup", Status: "active",
	}, testMeta)
	require.NoError(t, err)

	// A model is created with model information only; it starts unlinked.
	created, err := e.llm.CreateModel(e.platformAdmin, service.ModelInput{
		Type: model.ModelTypeText, Labels: "vision, reasoning",
		Name: "gpt-test", DisplayName: "GPT Test",
		InputPrice: 1, OutputPrice: 2, Currency: "CNY", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	require.Empty(t, created.Channels)
	require.Equal(t, model.BillingModeToken, created.BillingMode)
	require.Equal(t, model.ModelTypeText, created.Type)
	require.Equal(t, "vision, reasoning", created.Labels)

	// The same model name cannot be published twice.
	_, err = e.llm.CreateModel(e.platformAdmin, service.ModelInput{
		Name: "GPT-TEST", DisplayName: "Duplicate model",
		Currency: "CNY", Status: "active",
	}, testMeta)
	requireCode(t, err, "model_exists")

	// Another model may stay unlinked; only channels publish models.
	_, err = e.llm.CreateModel(e.platformAdmin, service.ModelInput{
		Name: "unlinked-model", DisplayName: "Unlinked model",
		Currency: "CNY", Status: "active",
	}, testMeta)
	require.NoError(t, err)

	_, err = e.llm.UpdateChannel(e.platformAdmin, primary.ID, service.ChannelInput{
		Name: primary.Name, DisplayName: primary.DisplayName, Provider: primary.Provider,
		BaseURL: primary.BaseURL, Status: primary.Status, Models: []int64{999999},
	}, testMeta)
	requireCode(t, err, "invalid_channel_model")

	// One channel can serve several models, and one model can be served by
	// several channels. The channel form owns the selection.
	linkModels(t, e, primary, created.ID)
	linkModels(t, e, backup, created.ID)
	require.Len(t, primary.Models, 1)
	require.Equal(t, created.ID, primary.Models[0].ModelID)

	listed, err := e.llm.ListModels(e.platformAdmin)
	require.NoError(t, err)
	require.Len(t, listed, 2)
	var listedModel *service.ModelView
	for index := range listed {
		if listed[index].ID == created.ID {
			listedModel = &listed[index]
		}
	}
	require.NotNil(t, listedModel)
	require.Len(t, listedModel.Channels, 2)
	require.Equal(t, primary.ID, listedModel.Channels[0].ChannelID, "higher priority channel is listed first")

	catalog, err := e.llm.ListCatalog()
	require.NoError(t, err)
	require.Len(t, catalog, 1, "unlinked models are not published")
	require.Equal(t, created.ID, catalog[0].ID)
	require.Equal(t, 2, catalog[0].ChannelCount)

	modelView, _, routed, err := e.llm.CatalogModel(created.ID)
	require.NoError(t, err)
	require.Equal(t, primary.ID, routed.ID)
	require.Equal(t, 2, modelView.ChannelCount)

	channels, err := e.llm.ListChannels(e.platformAdmin)
	require.NoError(t, err)
	require.Len(t, channels, 2)
	for _, channel := range channels {
		require.Equal(t, int64(1), channel.ModelCount)
		require.Len(t, channel.Models, 1)
	}

	result, err := e.llm.Chat(context.Background(), routed, &model.Model{Name: "gpt-test"}, []service.ChatMessage{{Role: "user", Content: "ping"}}, 32, service.ChatOptions{})
	require.NoError(t, err)
	require.Equal(t, "pong", result.Content)
	require.Equal(t, "Bearer sk-primary", gotAuth)

	// Clearing a channel's model list only removes that serving relation.
	cleared, err := e.llm.UpdateChannel(e.platformAdmin, backup.ID, service.ChannelInput{
		Name: backup.Name, DisplayName: backup.DisplayName, Provider: backup.Provider,
		BaseURL: backup.BaseURL, Status: backup.Status, Models: []int64{},
	}, testMeta)
	require.NoError(t, err)
	require.Zero(t, cleared.ModelCount)
	catalog, err = e.llm.ListCatalog()
	require.NoError(t, err)
	require.Equal(t, 1, catalog[0].ChannelCount)

	// Deleting a serving channel keeps the model itself in the catalog.
	require.NoError(t, e.llm.DeleteChannel(e.platformAdmin, primary.ID, testMeta))
	catalog, err = e.llm.ListCatalog()
	require.NoError(t, err)
	require.Empty(t, catalog)
	listed, err = e.llm.ListModels(e.platformAdmin)
	require.NoError(t, err)
	require.Len(t, listed, 2)
}

// A channel accepts any supported vendor. Vendors whose endpoints need extra
// credentials or signatures stay unsupported because a channel stores only one
// API key and one base URL.
func TestChannelProviderValidation(t *testing.T) {
	e := setupEnv(t)

	channel, err := e.llm.CreateChannel(e.platformAdmin, service.ChannelInput{
		Name: "deepseek-upstream", Provider: "deepseek", BaseURL: "https://api.deepseek.com",
		APIKey: "sk-deepseek", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	require.Equal(t, model.ChannelProviderDeepSeek, channel.Provider)
	require.Equal(t, model.ChannelProtocolOpenAI, channel.Protocol)
	require.Equal(t, model.CatalogProviderOther, model.ChannelProviderCategory(channel.Provider))

	_, err = e.llm.CreateChannel(e.platformAdmin, service.ChannelInput{
		Name: "azure-upstream", Provider: "azure", BaseURL: "https://example.openai.azure.com",
		APIKey: "sk-azure", Status: "active",
	}, testMeta)
	requireCode(t, err, "invalid_provider")

	_, err = e.llm.CreateChannel(e.platformAdmin, service.ChannelInput{
		Name: "bad-protocol", Provider: "openai", Protocol: "grpc", BaseURL: "https://upstream.example/v1",
		APIKey: "sk-bad", Status: "active",
	}, testMeta)
	requireCode(t, err, "invalid_protocol")
}

// A single channel serves any number of catalog models, and model records stay
// untouched when the channel disappears.
func TestChannelServesManyModels(t *testing.T) {
	e := setupEnv(t)
	channel, err := e.llm.CreateChannel(e.platformAdmin, service.ChannelInput{
		Name: "multi-model", Provider: "openai", BaseURL: "https://upstream.example/v1",
		APIKey: "sk-multi", Status: "active",
	}, testMeta)
	require.NoError(t, err)

	first, err := e.llm.CreateModel(e.platformAdmin, service.ModelInput{
		Name: "multi-text", DisplayName: "Multi Text", Type: model.ModelTypeText,
		InputPrice: 1, OutputPrice: 2, Currency: "CNY", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	second, err := e.llm.CreateModel(e.platformAdmin, service.ModelInput{
		Name: "multi-image", DisplayName: "Multi Image", Type: model.ModelTypeImage,
		UnitPrice: 0.5, Currency: "CNY", Status: "active",
	}, testMeta)
	require.NoError(t, err)

	linkModels(t, e, channel, first.ID, second.ID)
	require.Len(t, channel.Models, 2)

	listed, err := e.llm.ListModels(e.platformAdmin)
	require.NoError(t, err)
	require.Len(t, listed, 2)
	for _, item := range listed {
		require.Len(t, item.Channels, 1)
		require.Equal(t, channel.ID, item.Channels[0].ChannelID)
	}

	// Removing the channel deletes its links but not the models.
	require.NoError(t, e.llm.DeleteChannel(e.platformAdmin, channel.ID, testMeta))
	listed, err = e.llm.ListModels(e.platformAdmin)
	require.NoError(t, err)
	require.Len(t, listed, 2)
	for _, item := range listed {
		require.Empty(t, item.Channels)
	}
}

// A channel-model link may override the upstream model name and the limits the
// catalog model declares. Empty overrides inherit the model's own values, and
// the legacy ID-only update preserves settings already stored on the link.
func TestChannelModelOverridesAndInheritance(t *testing.T) {
	e := setupEnv(t)

	created, err := e.llm.CreateModel(e.platformAdmin, service.ModelInput{
		Name: "catalog-model", DisplayName: "Catalog Model",
		InputPrice: 1, OutputPrice: 2, Currency: "CNY",
		ContextLength: 128000, MaxOutput: 4096, RPM: 600, TPM: 90000,
		Status: "active",
	}, testMeta)
	require.NoError(t, err)
	require.Equal(t, 600, created.RPM)
	require.Equal(t, 90000, created.TPM)

	channel, err := e.llm.CreateChannel(e.platformAdmin, service.ChannelInput{
		Name: "override upstream", Provider: "openai", BaseURL: "https://upstream.example/v1",
		APIKey: "sk-override", Status: "active",
		ModelLinks: []service.ChannelModelInput{{
			ModelID: created.ID, UpstreamModel: "vendor-model",
			RPM: 120, TPM: 30000, ContextLength: 64000,
		}},
	}, testMeta)
	require.NoError(t, err)
	require.Len(t, channel.Models, 1)
	link := channel.Models[0]
	require.Equal(t, created.ID, link.ModelID)
	require.Equal(t, "vendor-model", link.UpstreamModel)
	require.Equal(t, 120, link.RPM)
	require.Equal(t, 30000, link.TPM)
	require.Equal(t, 64000, link.ContextLength)
	require.Equal(t, "vendor-model", link.EffectiveUpstreamModel)
	require.Equal(t, 120, link.EffectiveRPM)
	require.Equal(t, 30000, link.EffectiveTPM)
	require.Equal(t, 64000, link.EffectiveContextLength)

	preserved, err := e.llm.UpdateChannel(e.platformAdmin, channel.ID, service.ChannelInput{
		Name: channel.Name, Provider: channel.Provider, BaseURL: channel.BaseURL, Status: channel.Status,
		Models: []int64{created.ID},
	}, testMeta)
	require.NoError(t, err)
	require.Len(t, preserved.Models, 1)
	require.Equal(t, "vendor-model", preserved.Models[0].UpstreamModel)
	require.Equal(t, 120, preserved.Models[0].RPM)
	require.Equal(t, 30000, preserved.Models[0].TPM)
	require.Equal(t, 64000, preserved.Models[0].ContextLength)

	inherited, err := e.llm.UpdateChannel(e.platformAdmin, channel.ID, service.ChannelInput{
		Name: channel.Name, Provider: channel.Provider, BaseURL: channel.BaseURL, Status: channel.Status,
		ModelLinks: []service.ChannelModelInput{{ModelID: created.ID}},
	}, testMeta)
	require.NoError(t, err)
	require.Len(t, inherited.Models, 1)
	link = inherited.Models[0]
	require.Empty(t, link.UpstreamModel)
	require.Zero(t, link.RPM)
	require.Zero(t, link.TPM)
	require.Zero(t, link.ContextLength)
	require.Equal(t, "catalog-model", link.EffectiveUpstreamModel)
	require.Equal(t, 600, link.EffectiveRPM)
	require.Equal(t, 90000, link.EffectiveTPM)
	require.Equal(t, 128000, link.EffectiveContextLength)
}

// The mapped upstream name is what the provider sees; client-facing responses
// keep the catalog model name.
func TestChannelModelUpstreamMappingReachesProvider(t *testing.T) {
	e := setupEnv(t)

	var gotModel string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload struct {
			Model string `json:"model"`
		}
		require.NoError(t, json.NewDecoder(r.Body).Decode(&payload))
		gotModel = payload.Model
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"model":"vendor-model","choices":[{"index":0,"message":{"role":"assistant","content":"pong"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`)
	}))
	defer upstream.Close()

	channel, err := e.llm.CreateChannel(e.platformAdmin, service.ChannelInput{
		Name: "mapped upstream", Provider: "openai", BaseURL: upstream.URL + "/v1",
		APIKey: "sk-mapped", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	created, err := e.llm.CreateModel(e.platformAdmin, service.ModelInput{
		Name: "catalog-model", DisplayName: "Catalog Model",
		InputPrice: 1, OutputPrice: 2, Currency: "CNY", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	_, err = e.llm.UpdateChannel(e.platformAdmin, channel.ID, service.ChannelInput{
		Name: channel.Name, Provider: channel.Provider, BaseURL: channel.BaseURL, Status: channel.Status,
		ModelLinks: []service.ChannelModelInput{{
			ModelID: created.ID, UpstreamModel: "vendor-model",
		}},
	}, testMeta)
	require.NoError(t, err)

	var storedChannel model.Channel
	require.NoError(t, e.db.First(&storedChannel, channel.ID).Error)
	var storedModel model.Model
	require.NoError(t, e.db.First(&storedModel, created.ID).Error)

	result, err := e.llm.ChatWithRequest(context.Background(), &storedChannel, &storedModel, &dto.GeneralOpenAIRequest{
		Model:    "catalog-model",
		Messages: []dto.Message{{Role: "user", Content: "ping"}},
	})
	require.NoError(t, err)
	require.Equal(t, "vendor-model", gotModel)
	require.Equal(t, "catalog-model", result.Model)
	require.NotNil(t, result.Response)
	require.Equal(t, "catalog-model", result.Response.Model)
}

func TestLLMBillingQuotaAndTrial(t *testing.T) {
	e := setupEnv(t)
	owner := e.register(t, "billingowner")
	member := e.register(t, "billingmember")
	outsider := e.register(t, "billingoutsider")

	org, err := e.admin.CreateOrganization(e.platformAdmin, "Billing Org", "", owner.ID, testMeta)
	require.NoError(t, err)
	parentUnit, err := e.orgs.CreateUnit(owner, org.ID, 0, "Engineering", testMeta)
	require.NoError(t, err)
	childUnit, err := e.orgs.CreateUnit(owner, org.ID, parentUnit.ID, "Backend", testMeta)
	require.NoError(t, err)
	require.NoError(t, e.admin.AddMember(e.platformAdmin, org.ID, member.ID, model.OrgRoleMember, &childUnit.ID, testMeta))

	// An organization token exposes the creator's current department without
	// storing it, so moving the creator updates the token view.
	unitAdmin := e.register(t, "billingunitadmin")
	require.NoError(t, e.admin.AddMember(e.platformAdmin, org.ID, unitAdmin.ID, model.OrgRoleAdmin, &childUnit.ID, testMeta))
	unitToken, err := e.llm.CreateToken(unitAdmin, org.ID, service.TokenInput{Name: "Department key"}, testMeta)
	require.NoError(t, err)
	require.Equal(t, org.ID, unitToken.Token.OrganizationID)
	require.Equal(t, unitAdmin.ID, unitToken.Token.UserID)
	require.Equal(t, childUnit.ID, unitToken.Token.UnitID, "the token view derives the creator's current department")
	require.Equal(t, childUnit.Code, unitToken.Token.UnitCode)
	require.Equal(t, childUnit.Name, unitToken.Token.UnitName)
	require.NoError(t, e.orgs.SetMemberUnit(owner, org.ID, unitAdmin.ID, &parentUnit.ID, testMeta))
	tokens, err := e.llm.ListOrgTokens(unitAdmin, org.ID, true)
	require.NoError(t, err)
	require.Len(t, tokens, 1)
	require.Equal(t, parentUnit.ID, tokens[0].UnitID, "moving the creator updates the derived department")
	require.Equal(t, parentUnit.Code, tokens[0].UnitCode)
	require.Equal(t, parentUnit.Name, tokens[0].UnitName)
	require.NoError(t, e.orgs.SetMemberUnit(owner, org.ID, unitAdmin.ID, nil, testMeta))
	tokens, err = e.llm.ListOrgTokens(unitAdmin, org.ID, true)
	require.NoError(t, err)
	require.Len(t, tokens, 1)
	require.Zero(t, tokens[0].UnitID, "removing the creator's department clears the derived unit")
	require.Empty(t, tokens[0].UnitCode)
	require.Empty(t, tokens[0].UnitName)
	require.NoError(t, e.llm.DeleteToken(unitAdmin, org.ID, unitToken.Token.ID, testMeta))

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"model":"billing-model","choices":[{"message":{"role":"assistant","content":"ok"}}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`)
	}))
	defer upstream.Close()

	platformChannel, err := e.llm.CreateChannel(e.platformAdmin, service.ChannelInput{
		Name: "Billing Platform", Provider: "openai", BaseURL: upstream.URL, APIKey: "sk-platform", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	platformModel, err := e.llm.CreateModel(e.platformAdmin, service.ModelInput{
		Name: "billing-model", DisplayName: "Billing Model",
		InputPrice: 10, OutputPrice: 30, Currency: "CNY", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	linkModels(t, e, platformChannel, platformModel.ID)

	resolvedItem, _, err := e.llm.ResolveTokenModel(&model.APIToken{
		UserID: e.platformAdmin.ID, Status: model.TokenStatusActive,
	}, "billing-model")
	require.NoError(t, err)
	require.Equal(t, platformModel.ID, resolvedItem.ID)

	// An organization token without an assigned allowance cannot start a paid
	// request, even before the wallet is funded.
	orgToken, err := e.llm.CreateToken(member, org.ID, service.TokenInput{
		Name: "Org paid", RPM: 100,
	}, testMeta)
	require.NoError(t, err)
	orgResolved, err := e.llm.ResolveToken(orgToken.Key)
	require.NoError(t, err)
	require.Equal(t, member.ID, orgResolved.UserID)
	_, err = e.llm.PrepareCharge(orgResolved, resolvedItem, 1)
	requireCode(t, err, "member_quota_not_assigned")

	// Administrator top-up funds the organization wallet.
	balance, err := e.llm.AdjustOrgBalance(e.platformAdmin, org.ID, 10*service.MicrosPerCNY, "annual payment", testMeta)
	require.NoError(t, err)
	require.Equal(t, 10*service.MicrosPerCNY, balance)
	// The tenant administrator assigns the member a fixed allowance. It caps the
	// member's spending and leaves the wallet untouched.
	memberQuota, err := e.llm.SetMemberQuota(owner, org.ID, member.ID, service.MemberQuotaInput{
		QuotaMicros: service.MicrosPerCNY, Note: "member allowance",
	}, testMeta)
	require.NoError(t, err)
	require.Equal(t, service.MicrosPerCNY, memberQuota.QuotaMicros)
	var storedOrg model.Organization
	require.NoError(t, e.db.First(&storedOrg, org.ID).Error)
	require.Equal(t, int64(10*service.MicrosPerCNY), storedOrg.BalanceMicros, "assigning an allowance does not debit the wallet, so the balance still shows the total funded amount")
	var allocationRecords int64
	require.NoError(t, e.db.Model(&model.WalletTransaction{}).
		Where("owner_type = ? AND owner_id = ? AND kind IN ?", model.WalletOwnerOrg, org.ID,
			[]string{model.WalletKindAllocation, model.WalletKindReclaim}).
		Count(&allocationRecords).Error)
	require.Zero(t, allocationRecords, "reserving an allowance creates no wallet transaction")

	plan, err := e.llm.PrepareCharge(orgResolved, resolvedItem, service.MicrosPerCNY)
	require.NoError(t, err)
	require.Equal(t, service.BillingSourceOrgBalance, plan.Source)
	require.NotNil(t, plan.Member)
	require.True(t, plan.Capped)
	require.Equal(t, member.ID, plan.Member.UserID)

	// 100k prompt tokens at 10 CNY/M plus 30k completion tokens at 30 CNY/M = 1.9 CNY.
	cost := e.llm.CostMicros(resolvedItem, service.ChatUsage{PromptTokens: 100000, CompletionTokens: 30000})
	require.Equal(t, int64(1_900_000), cost)
	require.NoError(t, e.llm.SettleCharge(orgResolved, plan, resolvedItem, service.ChatUsage{PromptTokens: 100000, CompletionTokens: 30000}, service.CallTrace{}))

	// The allowance is a hard cap: only the allowance is charged. Settlement
	// debits the wallet for the usage and moves no other organization balance.
	var storedQuota model.OrganizationMember
	require.NoError(t, e.db.Where("organization_id = ? AND user_id = ?", org.ID, member.ID).First(&storedQuota).Error)
	require.Equal(t, service.MicrosPerCNY, storedQuota.UsedMicros, "member allowance is consumed first")
	require.Zero(t, storedQuota.RemainingMicros())
	require.NoError(t, e.db.First(&storedOrg, org.ID).Error)
	require.Equal(t, int64(9*service.MicrosPerCNY), storedOrg.BalanceMicros, "the wallet is charged only for the actual usage")

	// Once the allowance is used up the member's keys stop working.
	_, err = e.llm.PrepareCharge(orgResolved, resolvedItem, 1)
	requireCode(t, err, "member_quota_exhausted")

	var log model.UsageLog
	require.NoError(t, e.db.Where("token_id = ?", orgResolved.ID).Order("id DESC").First(&log).Error)
	require.Equal(t, member.ID, log.UserID)
	require.Equal(t, org.ID, log.OrganizationID)
	require.Equal(t, org.Name, log.OrganizationName)
	require.Equal(t, int64(1_000_000), log.ChargedMicros)
	require.Equal(t, service.BillingSourceMemberQuota, log.BillingSource)
	require.Equal(t, childUnit.ID, log.UnitID, "an organization call records the billing member's department id")
	require.Equal(t, childUnit.Code, log.UnitCode)
	require.Equal(t, childUnit.Name, log.UnitName)

	// Rejected organization calls snapshot the tenant name as well.
	require.NoError(t, e.llm.RecordFailedCall(orgResolved, nil, resolvedItem, service.CallTrace{}, "upstream_error"))
	var rejected model.UsageLog
	require.NoError(t, e.db.Where("token_id = ? AND status = ?", orgResolved.ID, service.CallStatusError).Order("id DESC").First(&rejected).Error)
	require.Equal(t, org.ID, rejected.OrganizationID)
	require.Equal(t, org.Name, rejected.OrganizationName)
	require.Equal(t, childUnit.ID, rejected.UnitID, "a rejected organization call also records the department")
	require.Equal(t, childUnit.Name, rejected.UnitName)

	quotaView, err := e.llm.OrgQuota(owner.ID, org.ID)
	require.NoError(t, err)
	require.True(t, quotaView.CanManage)
	require.True(t, quotaView.BalanceVisible)
	require.Equal(t, int64(9*service.MicrosPerCNY), quotaView.BalanceMicros)
	memberOrgView, err := e.llm.OrgQuota(member.ID, org.ID)
	require.NoError(t, err)
	require.False(t, memberOrgView.CanManage)
	require.False(t, memberOrgView.BalanceVisible)

	// Raising the allowance reserves more spendable money without touching the
	// wallet; clearing it releases the unused part and keeps the consumed part
	// spent.
	_, err = e.llm.SetMemberQuota(owner, org.ID, member.ID, service.MemberQuotaInput{QuotaMicros: 3 * service.MicrosPerCNY}, testMeta)
	require.NoError(t, err)
	require.NoError(t, e.db.First(&storedOrg, org.ID).Error)
	require.Equal(t, int64(9*service.MicrosPerCNY), storedOrg.BalanceMicros, "raising an allowance moves no wallet money")
	_, err = e.llm.SetMemberQuota(owner, org.ID, member.ID, service.MemberQuotaInput{}, testMeta)
	require.NoError(t, err)
	require.NoError(t, e.db.First(&storedOrg, org.ID).Error)
	require.Equal(t, int64(9*service.MicrosPerCNY), storedOrg.BalanceMicros)
	require.NoError(t, e.db.First(&storedQuota, storedQuota.ID).Error)
	require.Equal(t, service.MicrosPerCNY, storedQuota.UsedMicros)
	require.Zero(t, storedQuota.QuotaMicros)

	// An allowance cannot promise more than the wallet still holds after the
	// other members' unused allowances.
	_, err = e.llm.SetMemberQuota(owner, org.ID, member.ID, service.MemberQuotaInput{QuotaMicros: 100 * service.MicrosPerCNY}, testMeta)
	requireCode(t, err, "insufficient_org_quota")
	require.NoError(t, e.db.First(&storedOrg, org.ID).Error)
	require.Equal(t, int64(9*service.MicrosPerCNY), storedOrg.BalanceMicros)
	require.NoError(t, e.db.First(&storedQuota, storedQuota.ID).Error)
	require.Zero(t, storedQuota.QuotaMicros)

	_, err = e.llm.SetMemberQuota(member, org.ID, member.ID, service.MemberQuotaInput{QuotaMicros: 1}, testMeta)
	requireCode(t, err, "forbidden")
	_, err = e.llm.SetMemberQuota(owner, org.ID, outsider.ID, service.MemberQuotaInput{QuotaMicros: 1}, testMeta)
	requireCode(t, err, "invalid_billing_user")
	_, err = e.llm.SetMemberQuota(owner, org.ID, member.ID, service.MemberQuotaInput{QuotaMicros: 1}, testMeta)
	requireCode(t, err, "quota_below_used")

	// The organization quota is a separate allocation limit, not money: it
	// bounds the sum of member allowances without touching the wallet.
	settings, err := e.llm.SetOrgQuotaSettings(owner, org.ID, service.OrgQuotaSettingsInput{
		QuotaCapMicros: 2 * service.MicrosPerCNY,
	}, testMeta)
	require.NoError(t, err)
	require.Equal(t, 2*service.MicrosPerCNY, settings.QuotaCapMicros)
	require.Zero(t, settings.AllocatedMicros)
	require.Equal(t, 2*service.MicrosPerCNY, settings.UnallocatedMicros)

	// The wallet covers 3 CNY, but the cap only allows 2 CNY of allowances.
	_, err = e.llm.SetMemberQuota(owner, org.ID, member.ID, service.MemberQuotaInput{QuotaMicros: 3 * service.MicrosPerCNY}, testMeta)
	requireCode(t, err, "org_quota_cap_exceeded")
	_, err = e.llm.SetMemberQuota(owner, org.ID, member.ID, service.MemberQuotaInput{QuotaMicros: 2 * service.MicrosPerCNY}, testMeta)
	require.NoError(t, err)
	quotaView, err = e.llm.OrgQuota(owner.ID, org.ID)
	require.NoError(t, err)
	require.Equal(t, 2*service.MicrosPerCNY, quotaView.AllocatedMicros)
	require.Zero(t, quotaView.UnallocatedMicros)
	require.Equal(t, service.MicrosPerCNY, quotaView.TotalUsedMicros)
	require.False(t, quotaView.QuotaResetMonthly)
	require.Nil(t, quotaView.UsagePeriodStart)

	// The cap cannot be lowered below what members already hold.
	_, err = e.llm.SetOrgQuotaSettings(owner, org.ID, service.OrgQuotaSettingsInput{QuotaCapMicros: service.MicrosPerCNY}, testMeta)
	requireCode(t, err, "org_quota_cap_below_allocated")
	_, err = e.llm.SetOrgQuotaSettings(member, org.ID, service.OrgQuotaSettingsInput{}, testMeta)
	requireCode(t, err, "forbidden")

	// With the monthly reset on, a new calendar month clears the consumed part
	// of every member allowance so the configured amount is available again.
	_, err = e.llm.SetOrgQuotaSettings(owner, org.ID, service.OrgQuotaSettingsInput{
		QuotaCapMicros: 2 * service.MicrosPerCNY, QuotaResetMonthly: true,
	}, testMeta)
	require.NoError(t, err)
	require.NoError(t, e.db.Model(&model.OrganizationMember{}).
		Where("organization_id = ? AND user_id = ?", org.ID, member.ID).
		Update("used_micros", service.MicrosPerCNY).Error)
	require.NoError(t, e.db.Model(&model.Organization{}).Where("id = ?", org.ID).
		Update("quota_reset_at", time.Now().AddDate(0, -1, 0)).Error)
	resetView, err := e.llm.OrgQuota(owner.ID, org.ID)
	require.NoError(t, err)
	resetMember := int64(-1)
	for _, item := range resetView.Members {
		if item.UserID == member.ID {
			resetMember = item.UsedMicros
		}
	}
	require.Zero(t, resetMember, "a new month restores the member allowance")
	require.True(t, resetView.QuotaResetMonthly)
	require.NotNil(t, resetView.UsagePeriodStart)
	require.NotNil(t, resetView.UsagePeriodEnd)
	require.Zero(t, resetView.TotalUsedMicros)
	require.NoError(t, e.db.First(&storedQuota, storedQuota.ID).Error)
	require.Zero(t, storedQuota.UsedMicros)

	// A personal token calling a platform model needs a personal balance.
	personalToken, err := e.llm.CreateUserToken(member, service.TokenInput{Name: "My key"}, testMeta)
	require.NoError(t, err)
	personalResolved, err := e.llm.ResolveToken(personalToken.Key)
	require.NoError(t, err)
	_, err = e.llm.PrepareCharge(personalResolved, resolvedItem, 1)
	requireCode(t, err, "insufficient_quota")
	userBalance, err := e.llm.AdjustUserBalance(e.platformAdmin, member.ID, service.MicrosPerCNY, "personal top-up", testMeta)
	require.NoError(t, err)
	require.Equal(t, service.MicrosPerCNY, userBalance)
	personalPlan, err := e.llm.PrepareCharge(personalResolved, resolvedItem, service.MicrosPerCNY)
	require.NoError(t, err)
	require.Equal(t, service.BillingSourceUserBalance, personalPlan.Source)
	require.NoError(t, e.llm.SettleCharge(personalResolved, personalPlan, resolvedItem, service.ChatUsage{PromptTokens: 100000, CompletionTokens: 30000}, service.CallTrace{}))
	var storedMember model.User
	require.NoError(t, e.db.First(&storedMember, member.ID).Error)
	require.Zero(t, storedMember.BalanceMicros, "a wallet is never charged below zero")

	// The console trial lists platform models only.
	trialModels, err := e.llm.ListTrialModels()
	require.NoError(t, err)
	require.Len(t, trialModels, 1)
	require.Equal(t, platformModel.ID, trialModels[0].ID)
	require.Equal(t, model.ResourceScopePlatform, trialModels[0].Scope)

	personalTokens, err := e.llm.ListUserTokens(member)
	require.NoError(t, err)
	require.Len(t, personalTokens, 1, "personal token listing must query the token owner column")
	_, err = e.llm.ResolveUserToken(member.ID, personalToken.Token.ID)
	require.NoError(t, err)
	_, err = e.llm.ResolveUserToken(outsider.ID, personalToken.Token.ID)
	requireCode(t, err, "invalid_token")

	_, _, _, err = e.llm.TrialModelForToken(personalResolved, platformModel.ID)
	require.NoError(t, err, "a personal key can call platform models")

	// Legacy personal models are no longer callable through any route.
	var storedChannel model.Channel
	require.NoError(t, e.db.First(&storedChannel, platformChannel.ID).Error)
	legacyChannel := model.Channel{
		Scope: model.ResourceScopeUser, OwnerUserID: member.ID, Name: "Legacy personal channel",
		NameKey: "legacy personal channel", Provider: "openai", BaseURL: upstream.URL,
		APIKeyEncrypted: storedChannel.APIKeyEncrypted, APIKeySuffix: "user", Status: model.ResourceStatusActive,
	}
	require.NoError(t, e.db.Create(&legacyChannel).Error)
	legacyModel := model.Model{
		Scope: model.ResourceScopeUser, OwnerUserID: member.ID,
		Name: "my-model", NameKey: "my-model", DisplayName: "My Model",
		Currency: "CNY", Status: model.ResourceStatusActive,
	}
	require.NoError(t, e.db.Create(&legacyModel).Error)
	_, _, err = e.llm.ResolveTokenModel(personalResolved, "my-model")
	requireCode(t, err, "model_not_found")
	_, _, _, err = e.llm.TrialModelForToken(personalResolved, legacyModel.ID)
	requireCode(t, err, "model_not_found")

	restrictedToken, err := e.llm.CreateUserToken(member, service.TokenInput{
		Name: "Other model only", AllowedModels: []string{"my-model"},
	}, testMeta)
	require.NoError(t, err)
	restrictedResolved, err := e.llm.ResolveToken(restrictedToken.Key)
	require.NoError(t, err)
	_, _, _, err = e.llm.TrialModelForToken(restrictedResolved, platformModel.ID)
	requireCode(t, err, "model_not_found")

	updatedToken, err := e.llm.UpdateUserToken(member, restrictedToken.Token.ID, service.TokenInput{Name: "Renamed key"}, testMeta)
	require.NoError(t, err)
	require.Equal(t, "Renamed key", updatedToken.Name)
	disabledPersonal, err := e.llm.SetUserTokenStatus(member, restrictedToken.Token.ID, true, testMeta)
	require.NoError(t, err)
	require.Equal(t, model.TokenStatusDisabled, disabledPersonal.Status)
	_, err = e.llm.ResolveUserToken(member.ID, restrictedToken.Token.ID)
	requireCode(t, err, "invalid_token")
	enabledPersonal, err := e.llm.SetUserTokenStatus(member, restrictedToken.Token.ID, false, testMeta)
	require.NoError(t, err)
	require.Equal(t, model.TokenStatusActive, enabledPersonal.Status)
	require.NoError(t, e.llm.DeleteUserToken(member, restrictedToken.Token.ID, testMeta))
	_, err = e.llm.ResolveUserToken(member.ID, restrictedToken.Token.ID)
	requireCode(t, err, "invalid_token")

	require.NoError(t, e.db.First(&storedOrg, org.ID).Error)
	require.Equal(t, int64(9*service.MicrosPerCNY), storedOrg.BalanceMicros)
}

// Model scheduling picks the channel that serves a model: the per-model policy
// overrides the operations default, and each strategy orders the channels
// serving the model.
func TestModelSchedulingSelectsChannel(t *testing.T) {
	e := setupEnv(t)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"ok"}}]}`)
	}))
	defer upstream.Close()

	item, err := e.llm.CreateModel(e.platformAdmin, service.ModelInput{
		Name: "routing-model", DisplayName: "Routing Model",
		InputPrice: 1, OutputPrice: 1, Currency: "CNY", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	preferred, err := e.llm.CreateChannel(e.platformAdmin, service.ChannelInput{
		Name: "Preferred", Provider: "openai", BaseURL: upstream.URL, APIKey: "sk-preferred",
		Status: "active", Models: []int64{item.ID},
	}, testMeta)
	require.NoError(t, err)
	cheaper, err := e.llm.CreateChannel(e.platformAdmin, service.ChannelInput{
		Name: "Cheaper", Provider: "openai", BaseURL: upstream.URL, APIKey: "sk-cheaper",
		Status: "active", Models: []int64{item.ID},
	}, testMeta)
	require.NoError(t, err)

	token := &model.APIToken{
		UserID: e.platformAdmin.ID,
		Status: model.TokenStatusActive,
	}
	schedule := func(strategy string, channels []service.SchedulingChannelInput) {
		t.Helper()
		_, err := e.llm.UpdateModelScheduling(e.platformAdmin, item.ID, service.ModelSchedulingInput{
			Strategy: strategy, Channels: channels,
		}, testMeta)
		require.NoError(t, err)
	}
	resolve := func() *model.Channel {
		t.Helper()
		_, channel, err := e.llm.ResolveTokenModel(token, "routing-model")
		require.NoError(t, err)
		return channel
	}

	// Without a policy the operations default (auto) applies. Without probes
	// every channel scores the same, so the link priority tie-break keeps the
	// first-created channel.
	require.Equal(t, preferred.ID, resolve().ID, "the default strategy is used without a policy")

	schedule(model.ModelRoutingPriority, []service.SchedulingChannelInput{
		{ChannelID: preferred.ID, Priority: 10, Weight: 5},
		{ChannelID: cheaper.ID, Priority: 0, Weight: 1},
	})
	require.Equal(t, preferred.ID, resolve().ID, "priority favors the highest channel priority")

	// Recent health feeds the stability and auto strategies. Preferred is
	// stable; cheaper is failing.
	now := time.Now()
	probes := []model.ModelProbe{
		{ModelID: item.ID, ChannelID: preferred.ID, MeasuredAt: now.Add(-30 * time.Minute), LatencyMS: 500, Success: true},
		{ModelID: item.ID, ChannelID: cheaper.ID, MeasuredAt: now.Add(-30 * time.Minute), LatencyMS: 100, Success: false, ErrorClass: "timeout"},
	}
	for i := range probes {
		require.NoError(t, e.db.Create(&probes[i]).Error)
	}
	schedule(model.ModelRoutingStability, nil)
	require.Equal(t, preferred.ID, resolve().ID, "stability favors the highest success rate")

	schedule(model.ModelRoutingRoundRobin, nil)
	seen := map[int64]bool{}
	for range 40 {
		seen[resolve().ID] = true
	}
	require.True(t, seen[preferred.ID] && seen[cheaper.ID], "round robin spreads calls across channels")

	// Every strategy only considers the checked channels, so an unchecked
	// channel never receives traffic.
	schedule(model.ModelRoutingRoundRobin, []service.SchedulingChannelInput{
		{ChannelID: preferred.ID, Priority: 0, Weight: 1},
	})
	for range 6 {
		require.Equal(t, preferred.ID, resolve().ID, "unchecked channels are excluded from scheduling")
	}
	_, err = e.llm.UpdateModelScheduling(e.platformAdmin, item.ID, service.ModelSchedulingInput{
		Strategy: model.ModelRoutingRoundRobin,
		Channels: []service.SchedulingChannelInput{},
	}, testMeta)
	requireCode(t, err, "scheduling_channel_required")

	schedule(model.ModelRoutingWeight, []service.SchedulingChannelInput{
		{ChannelID: preferred.ID, Priority: 0, Weight: 1},
		{ChannelID: cheaper.ID, Priority: 0, Weight: 1000},
	})
	cheaperPicks := 0
	for range 40 {
		if resolve().ID == cheaper.ID {
			cheaperPicks++
		}
	}
	require.Greater(t, cheaperPicks, 20, "weight picks channels in proportion to their weight")

	// A disabled policy keeps its configuration but routes automatically
	// across every channel until it is enabled again.
	disabled := false
	_, err = e.llm.UpdateModelScheduling(e.platformAdmin, item.ID, service.ModelSchedulingInput{
		Strategy: model.ModelRoutingPriority,
		Enabled:  &disabled,
		Channels: []service.SchedulingChannelInput{{ChannelID: cheaper.ID, Priority: 0, Weight: 100}},
	}, testMeta)
	require.NoError(t, err)
	require.Equal(t, preferred.ID, resolve().ID, "a disabled policy routes automatically across all channels")

	enabled := true
	updated, err := e.llm.UpdateModelScheduling(e.platformAdmin, item.ID, service.ModelSchedulingInput{
		Strategy: model.ModelRoutingPriority,
		Enabled:  &enabled,
		Channels: []service.SchedulingChannelInput{{ChannelID: cheaper.ID, Priority: 0, Weight: 100}},
	}, testMeta)
	require.NoError(t, err)
	require.True(t, updated.Enabled)
	require.Equal(t, cheaper.ID, resolve().ID, "re-enabling a policy applies it again")

	_, err = e.llm.UpdateModelScheduling(e.platformAdmin, item.ID, service.ModelSchedulingInput{Strategy: model.ModelRoutingAuto}, testMeta)
	requireCode(t, err, "invalid_routing_strategy")
	_, err = e.llm.UpdateModelScheduling(e.platformAdmin, item.ID, service.ModelSchedulingInput{Strategy: "cost"}, testMeta)
	requireCode(t, err, "invalid_routing_strategy")
	_, err = e.llm.UpdateModelScheduling(e.platformAdmin, item.ID, service.ModelSchedulingInput{Strategy: "cheapest"}, testMeta)
	requireCode(t, err, "invalid_routing_strategy")
	_, err = e.llm.UpdateModelScheduling(e.platformAdmin, item.ID, service.ModelSchedulingInput{
		Strategy: model.ModelRoutingPriority,
		Channels: []service.SchedulingChannelInput{{ChannelID: 999999, Priority: 1, Weight: 1}},
	}, testMeta)
	requireCode(t, err, "invalid_scheduling_channel")

	// Deleting the configuration resets the channel order; without a policy the
	// gateway routes automatically across all channels.
	view, err := e.llm.DeleteModelScheduling(e.platformAdmin, item.ID, testMeta)
	require.NoError(t, err)
	require.False(t, view.HasPolicy)
	require.False(t, view.Enabled)
	require.Equal(t, model.ModelRoutingAuto, view.Strategy)
	for _, channel := range view.Channels {
		require.Zero(t, channel.Priority)
		require.Equal(t, 100, channel.Weight)
		require.True(t, channel.Scheduled)
	}
	require.Equal(t, preferred.ID, resolve().ID, "models without a policy route automatically across all channels")
}

// A smart route resolves an administrator-defined alias into ordered target
// models and retries a retryable upstream failure on the next target. Callers
// must explicitly allow the alias on their API key, as with any model name.
func TestSmartRouteFallsBackAcrossTargets(t *testing.T) {
	e := setupEnv(t)
	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = io.WriteString(w, `{"error":{"message":"overloaded"}}`)
	}))
	defer failing.Close()
	var healthyBody map[string]any
	healthy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&healthyBody)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"backup"}}],"usage":{"prompt_tokens":3,"completion_tokens":2}}`)
	}))
	defer healthy.Close()

	primary, err := e.llm.CreateModel(e.platformAdmin, service.ModelInput{
		Name: "route-primary", DisplayName: "Route Primary",
		InputPrice: 1, OutputPrice: 1, Currency: "CNY", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	backup, err := e.llm.CreateModel(e.platformAdmin, service.ModelInput{
		Name: "route-backup", DisplayName: "Route Backup",
		InputPrice: 2, OutputPrice: 2, Currency: "CNY", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	_, err = e.llm.CreateChannel(e.platformAdmin, service.ChannelInput{
		Name: "Primary Upstream", Provider: "openai", BaseURL: failing.URL, APIKey: "sk-primary",
		Status: "active", Models: []int64{primary.ID},
	}, testMeta)
	require.NoError(t, err)
	_, err = e.llm.CreateChannel(e.platformAdmin, service.ChannelInput{
		Name: "Backup Upstream", Provider: "openai", BaseURL: healthy.URL, APIKey: "sk-backup",
		Status: "active", Models: []int64{backup.ID},
	}, testMeta)
	require.NoError(t, err)

	route, err := e.llm.CreateSmartRoute(e.platformAdmin, service.SmartRouteInput{
		Name: "auto-route", DisplayName: "Auto Route", Strategy: model.SmartRouteStrategyPriority,
		Status: "active",
		Targets: []service.SmartRouteTargetInput{
			{ModelID: primary.ID, Priority: 0, Weight: 100},
			{ModelID: backup.ID, Priority: 1, Weight: 100},
		},
	}, testMeta)
	require.NoError(t, err)
	require.Len(t, route.Targets, 2)
	require.Equal(t, primary.ID, route.Targets[0].ModelID, "targets keep administrator priority order")

	token := &model.APIToken{
		UserID: e.platformAdmin.ID,
		Status: model.TokenStatusActive, AllowedModels: `["auto-route"]`,
	}
	items, routeName, err := e.llm.ResolveTokenModels(token, "auto-route")
	require.NoError(t, err)
	require.Equal(t, "auto-route", routeName)
	require.Len(t, items, 2)
	require.Equal(t, primary.ID, items[0].ID)
	require.Equal(t, backup.ID, items[1].ID)

	// Allowing a concrete model does not permit the alias, and allowing the
	// alias does not leak a model the token was not granted.
	restricted := &model.APIToken{
		UserID: e.platformAdmin.ID,
		Status: model.TokenStatusActive, AllowedModels: `["route-primary"]`,
	}
	_, _, err = e.llm.ResolveTokenModels(restricted, "auto-route")
	requireCode(t, err, "model_not_found")
	direct, directRoute, err := e.llm.ResolveTokenModels(restricted, "route-primary")
	require.NoError(t, err)
	require.Empty(t, directRoute)
	require.Len(t, direct, 1)

	request := &dto.GeneralOpenAIRequest{
		Model:    "auto-route",
		Messages: []dto.Message{{Role: "user", Content: "ping"}},
	}
	result, served, channel, attempts, err := e.llm.ChatRoute(context.Background(), token, items, request)
	require.NoError(t, err)
	require.NotNil(t, channel)
	require.Equal(t, backup.ID, served.ID, "a 5xx failure falls back to the next target")
	require.Equal(t, 2, attempts)
	require.Equal(t, "backup", result.Content)
	require.Equal(t, service.ChatUsage{PromptTokens: 3, CompletionTokens: 2, TotalTokens: 5}, result.Usage)
	for _, key := range []string{"temperature", "top_p", "frequency_penalty", "presence_penalty", "seed", "max_tokens"} {
		require.NotContains(t, healthyBody, key, "unset trial parameters stay absent")
	}

	// An alias stays distinct from catalog names and cannot repeat a target.
	_, err = e.llm.CreateSmartRoute(e.platformAdmin, service.SmartRouteInput{
		Name: "route-primary", Targets: []service.SmartRouteTargetInput{{ModelID: backup.ID, Weight: 100}},
	}, testMeta)
	requireCode(t, err, "smart_route_exists")
	_, err = e.llm.CreateSmartRoute(e.platformAdmin, service.SmartRouteInput{
		Name: "duplicate-route",
		Targets: []service.SmartRouteTargetInput{
			{ModelID: primary.ID, Weight: 100},
			{ModelID: primary.ID, Weight: 100},
		},
	}, testMeta)
	requireCode(t, err, "duplicate_smart_route_target")

	routes, err := e.llm.CatalogRoutes()
	require.NoError(t, err)
	require.Len(t, routes, 1)
	require.Equal(t, "auto-route", routes[0].Name)
	require.Len(t, routes[0].Targets, 2)

	// The trial pages resolve a route by its id. An allowed-model list must
	// grant the route alias, never the target models separately.
	detail, err := e.llm.CatalogRoute(route.ID)
	require.NoError(t, err)
	require.Equal(t, "auto-route", detail.Name)
	require.Len(t, detail.Targets, 2)
	require.Equal(t, primary.ID, detail.Targets[0].ModelID, "the trial view keeps configured order")

	trialItems, trialView, err := e.llm.TrialRoute(nil, route.ID)
	require.NoError(t, err)
	require.Equal(t, "auto-route", trialView.Name)
	require.Len(t, trialItems, 2)
	_, _, err = e.llm.TrialRoute(restricted, route.ID)
	requireCode(t, err, "model_not_found")

	temperature := 0.3
	topP := 0.85
	frequencyPenalty := 0.2
	presencePenalty := -0.4
	seed := int64(42)
	trialResult, trialServed, _, trialAttempts, err := e.llm.ChatCandidates(context.Background(), nil, trialItems,
		[]service.ChatMessage{{Role: "user", Content: "ping"}}, 64, service.ChatOptions{
			Temperature:      &temperature,
			TopP:             &topP,
			FrequencyPenalty: &frequencyPenalty,
			PresencePenalty:  &presencePenalty,
			Seed:             &seed,
		})
	require.NoError(t, err)
	require.Equal(t, backup.ID, trialServed.ID, "a trial route falls back to its next target")
	require.Equal(t, 2, trialAttempts)
	require.Equal(t, "backup", trialResult.Content)
	require.Equal(t, temperature, healthyBody["temperature"])
	require.Equal(t, topP, healthyBody["top_p"])
	require.Equal(t, frequencyPenalty, healthyBody["frequency_penalty"])
	require.Equal(t, presencePenalty, healthyBody["presence_penalty"])
	require.Equal(t, float64(seed), healthyBody["seed"])
	require.Equal(t, float64(64), healthyBody["max_tokens"])

	_, err = e.llm.CatalogRoute(route.ID + 1000)
	requireCode(t, err, "model_not_found")

	require.NoError(t, e.llm.DeleteSmartRoute(e.platformAdmin, route.ID, testMeta))
	_, _, err = e.llm.ResolveTokenModels(token, "auto-route")
	requireCode(t, err, "model_not_found")

	// A retryable provider failure is retried, while a request-shape error is
	// not.
	require.True(t, service.IsRetryableUpstreamError(&service.Error{
		Status: http.StatusBadGateway, Code: "upstream_error", UpstreamStatus: http.StatusServiceUnavailable,
	}))
	require.False(t, service.IsRetryableUpstreamError(&service.Error{
		Status: http.StatusBadGateway, Code: "upstream_error", UpstreamStatus: http.StatusBadRequest,
	}))
	require.True(t, service.IsRetryableUpstreamError(&service.Error{
		Status: http.StatusBadGateway, Code: "upstream_empty", UpstreamStatus: http.StatusOK,
	}), "an empty provider answer is worth trying on another model")
}

// A smart route orders its target models by the configured strategy. The
// strategy only reorders models; channel routing stays with the per-model
// scheduling policies.
func TestSmartRouteStrategies(t *testing.T) {
	e := setupEnv(t)
	dear, err := e.llm.CreateModel(e.platformAdmin, service.ModelInput{
		Name: "strategy-dear", DisplayName: "Strategy Dear",
		InputPrice: 3, OutputPrice: 3, Currency: "CNY", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	mid, err := e.llm.CreateModel(e.platformAdmin, service.ModelInput{
		Name: "strategy-mid", DisplayName: "Strategy Mid",
		InputPrice: 2, OutputPrice: 2, Currency: "CNY", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	cheap, err := e.llm.CreateModel(e.platformAdmin, service.ModelInput{
		Name: "strategy-cheap", DisplayName: "Strategy Cheap",
		InputPrice: 1, OutputPrice: 1, Currency: "CNY", Status: "active",
	}, testMeta)
	require.NoError(t, err)

	// The configured order is dear, mid, cheap. The legacy weighted key is
	// still accepted and stored under its new name.
	route, err := e.llm.CreateSmartRoute(e.platformAdmin, service.SmartRouteInput{
		Name: "multi-route", DisplayName: "Multi Route",
		Strategy: model.SmartRouteStrategyWeighted, Status: "active",
		Targets: []service.SmartRouteTargetInput{
			{ModelID: dear.ID, Priority: 0, Weight: 1},
			{ModelID: mid.ID, Priority: 1, Weight: 1},
			{ModelID: cheap.ID, Priority: 2, Weight: 1000},
		},
	}, testMeta)
	require.NoError(t, err)
	require.Equal(t, model.SmartRouteStrategyWeight, route.Strategy, "the legacy weighted key is stored as weight")

	update := func(strategy string, weights map[int64]int) {
		t.Helper()
		_, err := e.llm.UpdateSmartRoute(e.platformAdmin, route.ID, service.SmartRouteInput{
			Name: "multi-route", DisplayName: "Multi Route", Strategy: strategy, Status: "active",
			Targets: []service.SmartRouteTargetInput{
				{ModelID: dear.ID, Priority: 0, Weight: weights[dear.ID]},
				{ModelID: mid.ID, Priority: 1, Weight: weights[mid.ID]},
				{ModelID: cheap.ID, Priority: 2, Weight: weights[cheap.ID]},
			},
		}, testMeta)
		require.NoError(t, err)
	}
	weights := map[int64]int{dear.ID: 1, mid.ID: 1, cheap.ID: 1000}

	token := &model.APIToken{
		UserID: e.platformAdmin.ID,
		Status: model.TokenStatusActive, AllowedModels: `["multi-route"]`,
	}
	resolve := func() []int64 {
		t.Helper()
		items, name, err := e.llm.ResolveTokenModels(token, "multi-route")
		require.NoError(t, err)
		require.Equal(t, "multi-route", name)
		ids := make([]int64, 0, len(items))
		for _, item := range items {
			ids = append(ids, item.ID)
		}
		return ids
	}

	update(model.SmartRouteStrategyPriority, weights)
	require.Equal(t, []int64{dear.ID, mid.ID, cheap.ID}, resolve(), "priority keeps the configured order")

	// Dear answered both probes, mid failed its probe, and cheap has no probes
	// and therefore scores the 0.5 default.
	now := time.Now()
	probes := []model.ModelProbe{
		{ModelID: dear.ID, ChannelID: 0, MeasuredAt: now.Add(-20 * time.Minute), LatencyMS: 100, Success: true},
		{ModelID: dear.ID, ChannelID: 0, MeasuredAt: now.Add(-10 * time.Minute), LatencyMS: 120, Success: true},
		{ModelID: mid.ID, ChannelID: 0, MeasuredAt: now.Add(-10 * time.Minute), LatencyMS: 500, Success: false},
	}
	for i := range probes {
		require.NoError(t, e.db.Create(&probes[i]).Error)
	}
	update(model.SmartRouteStrategyStability, weights)
	require.Equal(t, []int64{dear.ID, cheap.ID, mid.ID}, resolve(),
		"most stable first uses the last hour of probes and defaults to 0.5")

	update(model.SmartRouteStrategyWeight, weights)
	weightedFirsts := make(map[int64]int, 3)
	for range 30 {
		weightedFirsts[resolve()[0]]++
	}
	require.GreaterOrEqual(t, weightedFirsts[cheap.ID], 25, "weighted picks the heavy target first")

	update(model.SmartRouteStrategyRoundRobin, weights)
	rotatedFirsts := make([]int64, 0, 9)
	for range 9 {
		rotatedFirsts = append(rotatedFirsts, resolve()[0])
	}
	require.Equal(t, []int64{
		dear.ID, mid.ID, cheap.ID,
		dear.ID, mid.ID, cheap.ID,
		dear.ID, mid.ID, cheap.ID,
	}, rotatedFirsts, "round robin rotates through the configured order")

	_, err = e.llm.UpdateSmartRoute(e.platformAdmin, route.ID, service.SmartRouteInput{
		Name: "multi-route", DisplayName: "Multi Route", Strategy: "cost", Status: "active",
		Targets: []service.SmartRouteTargetInput{{ModelID: dear.ID, Weight: 100}},
	}, testMeta)
	requireCode(t, err, "invalid_smart_route_strategy")
	_, err = e.llm.UpdateSmartRoute(e.platformAdmin, route.ID, service.SmartRouteInput{
		Name: "multi-route", DisplayName: "Multi Route", Strategy: "cheapest", Status: "active",
		Targets: []service.SmartRouteTargetInput{{ModelID: dear.ID, Weight: 100}},
	}, testMeta)
	requireCode(t, err, "invalid_smart_route_strategy")
}

// A member allowance is a hard cap and the only way to spend the organization
// wallet. A member without an allowance cannot call, and an exhausted
// allowance stops paid calls even while the wallet still holds funds.
func TestMemberQuotaIsAHardCap(t *testing.T) {
	e := setupEnv(t)
	owner := e.register(t, "capowner")
	member := e.register(t, "capmember")
	org, err := e.admin.CreateOrganization(e.platformAdmin, "Cap Org", "", owner.ID, testMeta)
	require.NoError(t, err)
	require.NoError(t, e.admin.AddMember(e.platformAdmin, org.ID, member.ID, model.OrgRoleMember, nil, testMeta))

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"ok"}}],"usage":{"prompt_tokens":1,"completion_tokens":1}}`)
	}))
	defer upstream.Close()
	channel, err := e.llm.CreateChannel(e.platformAdmin, service.ChannelInput{
		Name: "Cap Platform", Provider: "openai", BaseURL: upstream.URL, APIKey: "sk-cap", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	item, err := e.llm.CreateModel(e.platformAdmin, service.ModelInput{
		Name: "cap-model", DisplayName: "Cap Model",
		InputPrice: 10, OutputPrice: 30, Currency: "CNY", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	linkModels(t, e, channel, item.ID)

	orgToken, err := e.llm.CreateToken(member, org.ID, service.TokenInput{
		Name: "Cap key",
	}, testMeta)
	require.NoError(t, err)
	token, err := e.llm.ResolveToken(orgToken.Key)
	require.NoError(t, err)
	resolvedItem, resolvedChannel, err := e.llm.ResolveTokenModel(token, "cap-model")
	require.NoError(t, err)
	require.Equal(t, item.ID, resolvedItem.ID)

	_, err = e.llm.AdjustOrgBalance(e.platformAdmin, org.ID, 5*service.MicrosPerCNY, "annual payment", testMeta)
	require.NoError(t, err)

	// Without an allowance the member cannot spend the organization wallet.
	_, err = e.llm.PrepareCharge(token, resolvedItem, service.MicrosPerCNY)
	requireCode(t, err, "member_quota_not_assigned")

	var storedOrg model.Organization
	require.NoError(t, e.db.First(&storedOrg, org.ID).Error)
	require.Equal(t, int64(5*service.MicrosPerCNY), storedOrg.BalanceMicros)

	// An allowance is the member's hard cap. Assigning it moves no wallet money.
	_, err = e.llm.SetMemberQuota(owner, org.ID, member.ID, service.MemberQuotaInput{
		QuotaMicros: service.MicrosPerCNY, Note: "fixed allowance",
	}, testMeta)
	require.NoError(t, err)
	require.NoError(t, e.db.First(&storedOrg, org.ID).Error)
	require.Equal(t, int64(5*service.MicrosPerCNY), storedOrg.BalanceMicros, "assigning an allowance moves no wallet money")
	plan, err := e.llm.PrepareCharge(token, resolvedItem, service.MicrosPerCNY)
	require.NoError(t, err)
	require.True(t, plan.Capped)
	// 100k prompt tokens at 10 CNY/M = 1 CNY, exactly the allowance.
	require.NoError(t, e.llm.SettleCharge(token, plan, resolvedItem, service.ChatUsage{PromptTokens: 100000}, service.CallTrace{ChannelID: resolvedChannel.ID}))

	require.NoError(t, e.db.First(&storedOrg, org.ID).Error)
	require.Equal(t, int64(4*service.MicrosPerCNY), storedOrg.BalanceMicros, "settlement debits the wallet for member usage")

	// The allowance is used up: the call stops even while the wallet has funds.
	_, err = e.llm.PrepareCharge(token, resolvedItem, service.MicrosPerCNY)
	requireCode(t, err, "member_quota_exhausted")
	require.NoError(t, e.db.First(&storedOrg, org.ID).Error)
	require.Equal(t, int64(4*service.MicrosPerCNY), storedOrg.BalanceMicros, "the wallet is never used to cover an allowance overrun")

	// A fresh allowance restores the member's calls without touching the wallet.
	_, err = e.llm.SetMemberQuota(owner, org.ID, member.ID, service.MemberQuotaInput{
		QuotaMicros: 2 * service.MicrosPerCNY, Note: "top-up allowance",
	}, testMeta)
	require.NoError(t, err)
	require.NoError(t, e.db.First(&storedOrg, org.ID).Error)
	require.Equal(t, int64(4*service.MicrosPerCNY), storedOrg.BalanceMicros)
	plan, err = e.llm.PrepareCharge(token, resolvedItem, service.MicrosPerCNY)
	require.NoError(t, err)
	require.True(t, plan.Capped)
	require.NoError(t, e.llm.SettleCharge(token, plan, resolvedItem, service.ChatUsage{PromptTokens: 100000}, service.CallTrace{}))
	require.NoError(t, e.db.First(&storedOrg, org.ID).Error)
	require.Equal(t, int64(3*service.MicrosPerCNY), storedOrg.BalanceMicros)

	// Removing a member clears the unused allowance and leaves the wallet alone.
	_, err = e.llm.SetMemberQuota(owner, org.ID, member.ID, service.MemberQuotaInput{
		QuotaMicros: 3 * service.MicrosPerCNY, Note: "unused allowance",
	}, testMeta)
	require.NoError(t, err)
	require.NoError(t, e.db.First(&storedOrg, org.ID).Error)
	require.Equal(t, int64(3*service.MicrosPerCNY), storedOrg.BalanceMicros)
	require.NoError(t, e.orgs.RemoveMember(owner, org.ID, member.ID, testMeta))
	require.NoError(t, e.db.First(&storedOrg, org.ID).Error)
	require.Equal(t, int64(3*service.MicrosPerCNY), storedOrg.BalanceMicros)
	var removed model.OrganizationMember
	require.NoError(t, e.db.Where("organization_id = ? AND user_id = ?", org.ID, member.ID).First(&removed).Error)
	require.Equal(t, model.MemberStatusRemoved, removed.Status)
	require.Zero(t, removed.QuotaMicros)
	require.Zero(t, removed.UsedMicros)
}

// The member view of an organization is isolated to the caller: own keys,
// own allowance and own calls. Managers keep their organization-wide view
// through the manager endpoints.
func TestOrganizationMemberViewIsIsolated(t *testing.T) {
	e := setupEnv(t)
	owner := e.register(t, "viewowner")
	member := e.register(t, "viewmember")
	other := e.register(t, "viewother")
	org, err := e.admin.CreateOrganization(e.platformAdmin, "View Org", "", owner.ID, testMeta)
	require.NoError(t, err)
	require.NoError(t, e.admin.AddMember(e.platformAdmin, org.ID, member.ID, model.OrgRoleMember, nil, testMeta))
	require.NoError(t, e.admin.AddMember(e.platformAdmin, org.ID, other.ID, model.OrgRoleMember, nil, testMeta))

	_, err = e.llm.AdjustOrgBalance(e.platformAdmin, org.ID, 10*service.MicrosPerCNY, "test balance", testMeta)
	require.NoError(t, err)

	_, err = e.llm.SetMemberQuota(owner, org.ID, member.ID, service.MemberQuotaInput{
		QuotaMicros: 2 * service.MicrosPerCNY, Note: "member allowance",
	}, testMeta)
	require.NoError(t, err)
	_, err = e.llm.SetMemberQuota(owner, org.ID, other.ID, service.MemberQuotaInput{
		QuotaMicros: 3 * service.MicrosPerCNY, Note: "other allowance",
	}, testMeta)
	require.NoError(t, err)

	// A member may create keys, and the key always bills to its creator even
	// when the request names another member.
	memberKey, err := e.llm.CreateToken(member, org.ID, service.TokenInput{
		Name: "member-key",
	}, testMeta)
	require.NoError(t, err)
	require.Equal(t, member.ID, memberKey.Token.UserID)
	otherKey, err := e.llm.CreateToken(other, org.ID, service.TokenInput{Name: "other-key"}, testMeta)
	require.NoError(t, err)

	memberTokens, err := e.llm.ListOrgTokens(member, org.ID, false)
	require.NoError(t, err)
	require.Len(t, memberTokens, 1, "a member lists only their own keys")
	require.Equal(t, member.ID, memberTokens[0].UserID)
	require.Equal(t, memberKey.Key, memberTokens[0].Key)

	allTokens, err := e.llm.ListOrgTokens(owner, org.ID, false)
	require.NoError(t, err)
	require.Len(t, allTokens, 2, "a manager lists every key")
	for _, view := range allTokens {
		switch view.ID {
		case memberKey.Token.ID:
			require.Equal(t, memberKey.Key, view.Key)
		case otherKey.Token.ID:
			require.Equal(t, otherKey.Key, view.Key)
		}
	}
	ownTokens, err := e.llm.ListOrgTokens(owner, org.ID, true)
	require.NoError(t, err)
	require.Empty(t, ownTokens, "mine=1 narrows a manager to their own keys")

	// A member cannot edit, disable or delete another member's key.
	_, err = e.llm.UpdateToken(member, org.ID, otherKey.Token.ID, service.TokenInput{Name: "hijack"}, testMeta)
	require.ErrorIs(t, err, service.ErrNotFound)
	_, err = e.llm.SetTokenStatus(member, org.ID, otherKey.Token.ID, true, testMeta)
	require.ErrorIs(t, err, service.ErrNotFound)
	require.ErrorIs(t, e.llm.DeleteToken(member, org.ID, otherKey.Token.ID, testMeta), service.ErrNotFound)

	// Traffic limits live in traffic control, not on the key. A member controls
	// only their own keys, and renaming a key never changes its limits.
	_, err = e.llm.SetTokenTraffic(member, org.ID, otherKey.Token.ID, 10, 0, testMeta)
	require.ErrorIs(t, err, service.ErrNotFound)
	memberTraffic, err := e.llm.SetTokenTraffic(member, org.ID, memberKey.Token.ID, 10, 20, testMeta)
	require.NoError(t, err)
	require.Equal(t, 10, memberTraffic.RPM)
	require.Equal(t, 20, memberTraffic.TPM)
	_, err = e.llm.UpdateToken(member, org.ID, memberKey.Token.ID, service.TokenInput{Name: "renamed-key"}, testMeta)
	require.NoError(t, err)
	require.Equal(t, 10, e.llm.TokenTrafficLimits(memberKey.Token.ID).RPM, "renaming a key keeps its traffic limits")
	// Deleting the rule leaves the key in place and clears its stored limits.
	_, err = e.llm.DeleteTokenTraffic(member, org.ID, memberKey.Token.ID, testMeta)
	require.NoError(t, err)
	require.Zero(t, e.llm.TokenTrafficLimits(memberKey.Token.ID).RPM, "deleting a rule clears the stored limits")
	// Saving a rule with every limit at zero is the same as deleting it.
	_, err = e.llm.SetTokenTraffic(member, org.ID, memberKey.Token.ID, 0, 0, testMeta)
	require.NoError(t, err)
	require.Zero(t, e.llm.TokenTrafficLimits(memberKey.Token.ID).TPM, "an empty rule stores no limits")

	// Member chat resolves only keys the caller created in this organization.
	_, err = e.llm.ResolveMemberToken(member.ID, org.ID, otherKey.Token.ID)
	require.ErrorIs(t, err, service.ErrInvalidToken)
	resolved, err := e.llm.ResolveMemberToken(member.ID, org.ID, memberKey.Token.ID)
	require.NoError(t, err)
	require.Equal(t, member.ID, resolved.UserID)
	_, err = e.llm.ResolveMemberToken(other.ID, org.ID, memberKey.Token.ID)
	require.ErrorIs(t, err, service.ErrInvalidToken)

	// Call logs are attributed to the paying member. The member view shows
	// only that member's organization calls, never another member's or a
	// personal call.
	now := time.Now().UTC()
	require.NoError(t, e.db.Create(&model.UsageLog{
		UserID: member.ID, OrganizationID: org.ID,
		TokenID: memberKey.Token.ID, ModelName: "view-model", ChargedMicros: 100,
		BillingSource: service.BillingSourceOrgBalance, CreatedAt: now,
	}).Error)
	require.NoError(t, e.db.Create(&model.UsageLog{
		UserID: other.ID, OrganizationID: org.ID,
		TokenID: otherKey.Token.ID, ModelName: "view-model", ChargedMicros: 900,
		BillingSource: service.BillingSourceOrgBalance, CreatedAt: now,
	}).Error)
	require.NoError(t, e.db.Create(&model.UsageLog{
		UserID: member.ID, OrganizationID: 0,
		TokenID: 9, ModelName: "view-model", ChargedMicros: 5000,
		BillingSource: service.BillingSourceUserBalance, CreatedAt: now.Add(-time.Hour),
	}).Error)

	entries, total, err := e.llm.OrgMemberUsage(member.ID, org.ID, "", 1, 20)
	require.NoError(t, err)
	require.Equal(t, int64(1), total)
	require.Len(t, entries, 1)
	require.Equal(t, member.ID, entries[0].UserID)
	require.Equal(t, org.ID, entries[0].OrganizationID)

	// The manager call log still sees both organization calls.
	managerEntries, managerTotal, err := e.llm.OrgUsage(owner.ID, org.ID, "", 1, 20)
	require.NoError(t, err)
	require.Equal(t, int64(2), managerTotal)
	require.Len(t, managerEntries, 2)

	// The member overview reports the caller's own allowance and usage.
	overview, err := e.llm.OrgMemberOverview(member.ID, org.ID, "7d")
	require.NoError(t, err)
	require.Equal(t, int64(2*service.MicrosPerCNY), overview.QuotaMicros)
	require.Equal(t, int64(1), overview.Calls)
	require.Equal(t, int64(100), overview.ChargedMicros)

	// Outsiders cannot read the member view.
	outsider := e.register(t, "viewoutsider")
	_, _, err = e.llm.OrgMemberUsage(outsider.ID, org.ID, "", 1, 20)
	requireCode(t, err, "not_org_member")
	_, err = e.llm.OrgMemberOverview(outsider.ID, org.ID, "7d")
	requireCode(t, err, "not_org_member")
}

// Traffic control stores limits down the chain tenant -> member -> API key.
// Zero clears an override and inherits the level above, and a child limit can
// never exceed its parent.
func TestTrafficControlLimits(t *testing.T) {
	e := setupEnv(t)
	owner := e.register(t, "trafficowner")
	member := e.register(t, "trafficmember")
	org, err := e.admin.CreateOrganization(e.platformAdmin, "Traffic Org", "", owner.ID, testMeta)
	require.NoError(t, err)
	require.NoError(t, e.admin.AddMember(e.platformAdmin, org.ID, member.ID, model.OrgRoleMember, nil, testMeta))

	// Global defaults apply while neither the tenant nor the member is set.
	require.Equal(t, 10000, e.settings.TenantDefaultRPM())
	require.Equal(t, 1000000, e.settings.TenantDefaultTPM())
	require.Equal(t, 300, e.settings.UserDefaultRPM())
	require.Equal(t, 30000, e.settings.UserDefaultTPM())

	tenant, err := e.llm.SetTenantTraffic(e.platformAdmin, org.ID, 20000, 200000, testMeta)
	require.NoError(t, err)
	require.Equal(t, 20000, tenant.EffectiveRPM)
	require.Equal(t, 200000, tenant.EffectiveTPM)

	// A member limit cannot exceed the tenant limit.
	_, err = e.llm.SetMemberTraffic(owner, org.ID, member.ID, 20001, 200000, testMeta)
	requireCode(t, err, "member_limits_exceed_tenant")

	memberView, err := e.llm.SetMemberTraffic(owner, org.ID, member.ID, 5000, 50000, testMeta)
	require.NoError(t, err)
	require.Equal(t, 5000, memberView.EffectiveRPM)
	require.Equal(t, 50000, memberView.EffectiveTPM)

	// An API key that bills to the member cannot exceed the member limit.
	_, err = e.llm.CreateToken(member, org.ID, service.TokenInput{
		Name: "Too fast", RPM: 5001,
	}, testMeta)
	requireCode(t, err, "token_limits_exceed_parent")
	_, err = e.llm.CreateToken(member, org.ID, service.TokenInput{
		Name: "Within limits", RPM: 5000, TPM: 50000,
	}, testMeta)
	require.NoError(t, err)

	// The administrator may lower a tenant limit at any time, even below an
	// existing member limit. The stored member limit is kept, but the smaller
	// tenant limit takes effect.
	lowered, err := e.llm.SetTenantTraffic(e.platformAdmin, org.ID, 4000, 40000, testMeta)
	require.NoError(t, err)
	require.Equal(t, 4000, lowered.EffectiveRPM)
	require.Equal(t, 40000, lowered.EffectiveTPM)
	loweredView, err := e.llm.OrgTraffic(owner.ID, org.ID)
	require.NoError(t, err)
	require.Len(t, loweredView.Members, 1)
	require.Equal(t, 5000, loweredView.Members[0].RPM, "the stored member limit is kept")
	require.Equal(t, 4000, loweredView.Members[0].EffectiveRPM, "the smaller tenant limit takes effect")
	require.Equal(t, 40000, loweredView.Members[0].EffectiveTPM)

	// API keys that already exceed the lowered limit keep their configured
	// value, are listed for the red mark, and use the smaller effective limit.
	tokens, err := e.llm.ListOrgTokens(owner, org.ID, false)
	require.NoError(t, err)
	var cappedToken service.TokenView
	for _, item := range tokens {
		if item.Name == "Within limits" {
			cappedToken = item
			break
		}
	}
	require.Equal(t, 5000, cappedToken.RPM, "the configured token limit is kept")
	require.Equal(t, 4000, cappedToken.EffectiveRPM)
	require.Equal(t, 50000, cappedToken.TPM)
	require.Equal(t, 40000, cappedToken.EffectiveTPM)

	// Personal keys inherit the global personal default, not the tenant limit.
	_, err = e.llm.CreateUserToken(member, service.TokenInput{Name: "Personal too fast", RPM: 301}, testMeta)
	requireCode(t, err, "token_limits_exceed_parent")
	_, err = e.llm.CreateUserToken(member, service.TokenInput{Name: "Personal within limits", RPM: 300, TPM: 30000}, testMeta)
	require.NoError(t, err)

	// Lowering a global default below an explicit child limit is refused so the
	// hierarchy never becomes inconsistent.
	current := e.settings.View()
	_, err = e.settings.Update(e.platformAdmin, service.SettingsInput{
		DefaultMaxOrgs:       current.DefaultMaxOrgs,
		TrialDailyLimit:      current.TrialDailyLimit,
		TrialRPM:             current.TrialRPM,
		TrialRequireLogin:    current.TrialRequireLogin,
		StoreRequestPayloads: current.StoreRequestPayloads,
		TenantDefaultRPM:     current.TenantDefaultRPM,
		TenantDefaultTPM:     current.TenantDefaultTPM,
		UserDefaultRPM:       299,
		UserDefaultTPM:       current.UserDefaultTPM,
	}, testMeta)
	requireCode(t, err, "traffic_defaults_exceed_children")

	// Only explicitly configured records are listed.
	admin, err := e.llm.AdminTraffic(e.platformAdmin)
	require.NoError(t, err)
	require.Len(t, admin.Tenants, 1)
	require.Equal(t, org.ID, admin.Tenants[0].ID)
	options, err := e.llm.TenantTrafficOptions(e.platformAdmin)
	require.NoError(t, err)
	require.Len(t, options, 1)
	require.Equal(t, org.ID, options[0].ID)
	ownerView, err := e.llm.OrgTraffic(owner.ID, org.ID)
	require.NoError(t, err)
	require.Len(t, ownerView.Members, 1)
	require.Equal(t, 5000, ownerView.Members[0].RPM)
	require.Equal(t, 4000, ownerView.Members[0].EffectiveRPM)

	// Clearing a member override deletes the record and falls back to the tenant
	// limit. The cleared member no longer appears in the list.
	_, err = e.llm.SetMemberTraffic(owner, org.ID, member.ID, 0, 0, testMeta)
	require.NoError(t, err)
	view, err := e.llm.OrgTraffic(member.ID, org.ID)
	require.NoError(t, err)
	require.False(t, view.CanManage)
	require.Empty(t, view.Members, "a member without a record is not listed")
	require.Equal(t, 4000, view.EffectiveRPM)
	require.Equal(t, 40000, view.EffectiveTPM)

	// Clearing the tenant limit removes it from the administrator's list.
	_, err = e.llm.SetTenantTraffic(e.platformAdmin, org.ID, 0, 0, testMeta)
	require.NoError(t, err)
	admin, err = e.llm.AdminTraffic(e.platformAdmin)
	require.NoError(t, err)
	require.Empty(t, admin.Tenants)

	// A tenant limit has no upper bound of its own: the administrator may set it
	// above the global validation ceiling used for member and key limits.
	big, err := e.llm.SetTenantTraffic(e.platformAdmin, org.ID, 2_000_000, 2_000_000_000, testMeta)
	require.NoError(t, err)
	require.Equal(t, 2_000_000, big.EffectiveRPM)
	require.Equal(t, 2_000_000_000, big.EffectiveTPM)

	// Only owners and admins may change another member's limit.
	_, err = e.llm.SetMemberTraffic(member, org.ID, owner.ID, 100, 100, testMeta)
	requireCode(t, err, "forbidden")

	// Personal traffic limits apply to a regular account's personal API keys,
	// including when the account is also an active organization member.
	personalUser := e.register(t, "personaluser")
	userOptions, err := e.llm.UserTrafficOptions(e.platformAdmin)
	require.NoError(t, err)
	optionIDs := make(map[int64]bool, len(userOptions))
	for _, option := range userOptions {
		optionIDs[option.ID] = true
	}
	require.True(t, optionIDs[personalUser.ID])
	require.True(t, optionIDs[member.ID], "organization members remain eligible for personal limits")
	require.True(t, optionIDs[owner.ID])
	require.False(t, optionIDs[e.platformAdmin.ID], "staff accounts are not offered")

	_, err = e.llm.SetUserTraffic(owner, personalUser.ID, 1, 1, testMeta)
	requireCode(t, err, "forbidden")

	personalView, err := e.llm.SetUserTraffic(e.platformAdmin, personalUser.ID, 3000, 30000, testMeta)
	require.NoError(t, err)
	require.Equal(t, 3000, personalView.EffectiveRPM)
	require.Equal(t, 30000, personalView.EffectiveTPM)

	admin, err = e.llm.AdminTraffic(e.platformAdmin)
	require.NoError(t, err)
	require.Len(t, admin.Users, 1)
	require.Equal(t, personalUser.ID, admin.Users[0].UserID)

	// A personal API key cannot exceed the account limit and inherits it when
	// the key has no limit of its own.
	_, err = e.llm.CreateUserToken(personalUser, service.TokenInput{Name: "Personal user too fast", RPM: 3001}, testMeta)
	requireCode(t, err, "token_limits_exceed_parent")
	personalTokenCreated, err := e.llm.CreateUserToken(personalUser, service.TokenInput{
		Name: "Personal user within", RPM: 3000, TPM: 30000,
	}, testMeta)
	require.NoError(t, err)
	require.Equal(t, 3000, personalTokenCreated.Token.EffectiveRPM)
	require.Equal(t, 30000, personalTokenCreated.Token.EffectiveTPM)

	// Lowering the user limit keeps the configured key limits but the smaller
	// account limit takes effect.
	_, err = e.llm.SetUserTraffic(e.platformAdmin, personalUser.ID, 2000, 20000, testMeta)
	require.NoError(t, err)
	userTokens, err := e.llm.ListUserTokens(personalUser)
	require.NoError(t, err)
	require.Len(t, userTokens, 1)
	require.Equal(t, 3000, userTokens[0].RPM)
	require.Equal(t, 2000, userTokens[0].EffectiveRPM)
	require.Equal(t, 30000, userTokens[0].TPM)
	require.Equal(t, 20000, userTokens[0].EffectiveTPM)

	// Clearing the user limit removes the record and falls back to the global
	// personal default.
	cleared, err := e.llm.SetUserTraffic(e.platformAdmin, personalUser.ID, 0, 0, testMeta)
	require.NoError(t, err)
	require.Equal(t, e.settings.UserDefaultRPM(), cleared.EffectiveRPM)
	require.Equal(t, e.settings.UserDefaultTPM(), cleared.EffectiveTPM)
	admin, err = e.llm.AdminTraffic(e.platformAdmin)
	require.NoError(t, err)
	require.Empty(t, admin.Users)
}

// Billing follows the model family: text is priced per token, image per
// generated image and audio/video per second. Usage quantities are recorded on
// the usage log so administrators can audit non-token charges.
func TestBillingModesChargeUsageUnits(t *testing.T) {
	e := setupEnv(t)

	// A new model defaults to the billing mode of its family.
	textModel, err := e.llm.CreateModel(e.platformAdmin, service.ModelInput{
		Name: "billing-text", DisplayName: "Text Model", Type: model.ModelTypeText,
		InputPrice: 2, OutputPrice: 4, Currency: "CNY", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	require.Equal(t, model.BillingModeToken, textModel.BillingMode)

	imageModel, err := e.llm.CreateModel(e.platformAdmin, service.ModelInput{
		Name: "billing-image", DisplayName: "Image Model", Type: model.ModelTypeImage,
		UnitPrice: 0.5, Currency: "CNY", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	require.Equal(t, model.BillingModeImage, imageModel.BillingMode)
	require.Equal(t, float64(0.5), imageModel.UnitPrice)

	videoModel, err := e.llm.CreateModel(e.platformAdmin, service.ModelInput{
		Name: "billing-video", DisplayName: "Video Model", Type: model.ModelTypeVideo,
		UnitPrice: 0.1, Currency: "CNY", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	require.Equal(t, model.BillingModeDuration, videoModel.BillingMode)

	audioModel, err := e.llm.CreateModel(e.platformAdmin, service.ModelInput{
		Name: "billing-audio", DisplayName: "Audio Model", Type: model.ModelTypeAudio,
		UnitPrice: 0.1, Currency: "CNY", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	require.Equal(t, model.BillingModeDuration, audioModel.BillingMode)

	// An explicit mode is normalized and wins over the family default.
	override, err := e.llm.CreateModel(e.platformAdmin, service.ModelInput{
		Name: "billing-override", DisplayName: "Override Model", Type: model.ModelTypeImage,
		BillingMode: "DURATION", UnitPrice: 2, Currency: "CNY", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	require.Equal(t, model.BillingModeDuration, override.BillingMode)

	// Unknown modes and negative unit prices are rejected.
	_, err = e.llm.CreateModel(e.platformAdmin, service.ModelInput{
		Name: "billing-bad-mode", DisplayName: "Bad Mode", Type: model.ModelTypeImage,
		BillingMode: "request", Currency: "CNY", Status: "active",
	}, testMeta)
	requireCode(t, err, "invalid_billing_mode")
	_, err = e.llm.CreateModel(e.platformAdmin, service.ModelInput{
		Name: "billing-bad-price", DisplayName: "Bad Price", Type: model.ModelTypeImage,
		UnitPrice: -1, Currency: "CNY", Status: "active",
	}, testMeta)
	requireCode(t, err, "invalid_unit_price")

	// Token billing is unchanged: list price is per million tokens.
	require.Equal(t, int64(400_000), e.llm.CostMicros(&model.Model{
		BillingMode: model.BillingModeToken, InputPrice: 2, OutputPrice: 4, Currency: "CNY",
	}, service.ChatUsage{PromptTokens: 100000, CompletionTokens: 50000}))
	// Image billing charges per generated image.
	require.Equal(t, int64(2_000_000), e.llm.CostMicros(&model.Model{
		BillingMode: model.BillingModeImage, UnitPrice: 0.5, Currency: "CNY",
	}, service.ChatUsage{ImageCount: 4}))
	// Duration billing charges per second, including fractional seconds.
	require.Equal(t, int64(150_000), e.llm.CostMicros(&model.Model{
		BillingMode: model.BillingModeDuration, UnitPrice: 0.1, Currency: "CNY",
	}, service.ChatUsage{DurationMillis: 1500}))
	// USD list prices are converted with the configured rate.
	require.Equal(t, int64(7_200_000), e.llm.CostMicros(&model.Model{
		BillingMode: model.BillingModeImage, UnitPrice: 1, Currency: "USD",
	}, service.ChatUsage{ImageCount: 1}))
	// Malformed usage never produces a negative or unbounded charge.
	require.Zero(t, e.llm.CostMicros(&model.Model{
		BillingMode: model.BillingModeImage, UnitPrice: 0.5, Currency: "CNY",
	}, service.ChatUsage{ImageCount: -3}))
	require.Zero(t, e.llm.CostMicros(&model.Model{
		BillingMode: model.BillingModeDuration, UnitPrice: 0.1, Currency: "CNY",
	}, service.ChatUsage{DurationMillis: -1000}))
	require.Equal(t, int64(1_000_000_000_000), e.llm.CostMicros(&model.Model{
		BillingMode: model.BillingModeDuration, UnitPrice: 10, Currency: "CNY",
	}, service.ChatUsage{DurationMillis: 10_000_000_000}))

	// The pre-flight estimate reserves one billed unit for non-token models.
	require.Equal(t, int64(500_000), e.llm.EstimateCostMicros(&model.Model{
		BillingMode: model.BillingModeImage, UnitPrice: 0.5, Currency: "CNY",
	}, nil, 0))
	require.Equal(t, int64(100_000), e.llm.EstimateCostMicros(&model.Model{
		BillingMode: model.BillingModeDuration, UnitPrice: 0.1, Currency: "CNY",
	}, nil, 0))

	// Settlement records the billed unit on the usage log.
	payer := e.register(t, "billingpayer")
	_, err = e.llm.AdjustUserBalance(e.platformAdmin, payer.ID, 10*service.MicrosPerCNY, "test top-up", testMeta)
	require.NoError(t, err)
	paid, err := e.llm.CreateUserToken(payer, service.TokenInput{Name: "Image key"}, testMeta)
	require.NoError(t, err)
	resolved, err := e.llm.ResolveToken(paid.Key)
	require.NoError(t, err)

	var storedImage model.Model
	require.NoError(t, e.db.First(&storedImage, imageModel.ID).Error)
	plan, err := e.llm.PrepareCharge(resolved, &storedImage, 1)
	require.NoError(t, err)
	require.NoError(t, e.llm.SettleCharge(resolved, plan, &storedImage, service.ChatUsage{ImageCount: 3}, service.CallTrace{}))
	var log model.UsageLog
	require.NoError(t, e.db.Where("token_id = ?", resolved.ID).Order("id DESC").First(&log).Error)
	require.Equal(t, 3, log.ImageCount)
	require.Zero(t, log.DurationMillis)
	require.Equal(t, int64(1_500_000), log.CostMicros)

	var storedVideo model.Model
	require.NoError(t, e.db.First(&storedVideo, videoModel.ID).Error)
	plan, err = e.llm.PrepareCharge(resolved, &storedVideo, 1)
	require.NoError(t, err)
	require.NoError(t, e.llm.SettleCharge(resolved, plan, &storedVideo, service.ChatUsage{DurationMillis: 2500}, service.CallTrace{}))
	var videoLog model.UsageLog
	require.NoError(t, e.db.Where("token_id = ?", resolved.ID).Order("id DESC").First(&videoLog).Error)
	require.Equal(t, int64(2500), videoLog.DurationMillis)
	require.Equal(t, int64(250_000), videoLog.CostMicros)
}

// TestModelComparison measures two text models independently: both receive the
// same prompt concurrently, each side reports its own usage and cost, and a
// provider failure only invalidates that side of the comparison.
func TestModelComparison(t *testing.T) {
	e := setupEnv(t)

	var firstBody, secondBody map[string]any
	upstream := func(answer string, body *map[string]any) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewDecoder(r.Body).Decode(body)
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"model":"`+answer+`","choices":[{"message":{"role":"assistant","content":"`+answer+`"}}],"usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15}}`)
		}))
	}
	firstUpstream := upstream("first answer", &firstBody)
	defer firstUpstream.Close()
	secondUpstream := upstream("second answer", &secondBody)
	defer secondUpstream.Close()

	firstChannel, err := e.llm.CreateChannel(e.platformAdmin, service.ChannelInput{
		Name: "Compare first", Provider: "openai", BaseURL: firstUpstream.URL, APIKey: "sk-first", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	secondChannel, err := e.llm.CreateChannel(e.platformAdmin, service.ChannelInput{
		Name: "Compare second", Provider: "openai", BaseURL: secondUpstream.URL, APIKey: "sk-second", Status: "active",
	}, testMeta)
	require.NoError(t, err)

	firstModel, err := e.llm.CreateModel(e.platformAdmin, service.ModelInput{
		Name: "compare-first", DisplayName: "Compare First",
		InputPrice: 1, OutputPrice: 2, Currency: "CNY", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	secondModel, err := e.llm.CreateModel(e.platformAdmin, service.ModelInput{
		Name: "compare-second", DisplayName: "Compare Second",
		InputPrice: 3, OutputPrice: 6, Currency: "CNY", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	imageModel, err := e.llm.CreateModel(e.platformAdmin, service.ModelInput{
		Name: "compare-image", DisplayName: "Compare Image", Type: model.ModelTypeImage,
		UnitPrice: 1, Currency: "CNY", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	linkModels(t, e, firstChannel, firstModel.ID, imageModel.ID)
	linkModels(t, e, secondChannel, secondModel.ID)

	result, err := e.llm.CompareModels(context.Background(), service.ModelComparisonInput{
		ModelAID: firstModel.ID, ModelBID: secondModel.ID, Prompt: "compare this",
	})
	require.NoError(t, err)
	require.Len(t, result.Runs, 2)
	require.Equal(t, "first answer", result.Runs[0].Content)
	require.Equal(t, "second answer", result.Runs[1].Content)
	require.Equal(t, 10, result.Runs[0].Usage.PromptTokens)
	require.Equal(t, 5, result.Runs[0].Usage.CompletionTokens)
	require.Equal(t, int64(20), result.Runs[0].CostMicros)
	require.Equal(t, int64(60), result.Runs[1].CostMicros)
	require.Equal(t, firstModel.ID, result.RecommendedModelID)
	require.NotEmpty(t, result.Recommendation)
	require.Empty(t, result.Runs[0].ErrorCode)
	for _, key := range []string{"temperature", "top_p", "frequency_penalty", "presence_penalty", "seed", "max_tokens"} {
		require.NotContains(t, firstBody, key, "unset comparison parameters stay absent")
	}

	temperature := 0.2
	topP := 0.8
	frequencyPenalty := 0.1
	presencePenalty := -0.2
	seed := int64(7)
	result, err = e.llm.CompareModels(context.Background(), service.ModelComparisonInput{
		ModelAID: firstModel.ID, ModelBID: secondModel.ID, Prompt: "compare this", MaxTokens: 128,
		Options: service.ChatOptions{
			Temperature:      &temperature,
			TopP:             &topP,
			FrequencyPenalty: &frequencyPenalty,
			PresencePenalty:  &presencePenalty,
			Seed:             &seed,
		},
	})
	require.NoError(t, err)
	require.Len(t, result.Runs, 2)
	for _, body := range []map[string]any{firstBody, secondBody} {
		require.Equal(t, temperature, body["temperature"])
		require.Equal(t, topP, body["top_p"])
		require.Equal(t, frequencyPenalty, body["frequency_penalty"])
		require.Equal(t, presencePenalty, body["presence_penalty"])
		require.Equal(t, float64(seed), body["seed"])
		require.Equal(t, float64(128), body["max_tokens"])
	}

	invalidTemperature := 2.5
	_, err = e.llm.CompareModels(context.Background(), service.ModelComparisonInput{
		ModelAID: firstModel.ID, ModelBID: secondModel.ID, Prompt: "compare this",
		Options: service.ChatOptions{Temperature: &invalidTemperature},
	})
	requireCode(t, err, "invalid_temperature")

	_, err = e.llm.CompareModels(context.Background(), service.ModelComparisonInput{
		ModelAID: firstModel.ID, ModelBID: secondModel.ID, Prompt: "compare this", MaxTokens: 200001,
	})
	requireCode(t, err, "invalid_comparison_tokens")

	_, err = e.llm.CompareModels(context.Background(), service.ModelComparisonInput{
		ModelAID: firstModel.ID, ModelBID: firstModel.ID, Prompt: "compare this",
	})
	requireCode(t, err, "invalid_comparison_models")

	_, err = e.llm.CompareModels(context.Background(), service.ModelComparisonInput{
		ModelAID: firstModel.ID, ModelBID: imageModel.ID, Prompt: "compare this",
	})
	requireCode(t, err, "invalid_model_comparison")

	// One upstream failure is reported on that side only.
	failingUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = io.WriteString(w, `{"error":"upstream down"}`)
	}))
	defer failingUpstream.Close()
	failingChannel, err := e.llm.CreateChannel(e.platformAdmin, service.ChannelInput{
		Name: "Compare failing", Provider: "openai", BaseURL: failingUpstream.URL, APIKey: "sk-failing", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	failingModel, err := e.llm.CreateModel(e.platformAdmin, service.ModelInput{
		Name: "compare-failing", DisplayName: "Compare Failing",
		InputPrice: 1, OutputPrice: 1, Currency: "CNY", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	linkModels(t, e, failingChannel, failingModel.ID)

	partial, err := e.llm.CompareModels(context.Background(), service.ModelComparisonInput{
		ModelAID: firstModel.ID, ModelBID: failingModel.ID, Prompt: "compare this", MaxTokens: 64,
	})
	require.NoError(t, err)
	require.Empty(t, partial.Runs[0].ErrorCode)
	require.Equal(t, "upstream_error", partial.Runs[1].ErrorCode)
	require.Equal(t, firstModel.ID, partial.RecommendedModelID)
	require.Equal(t, "only_success", partial.Recommendation)
}

// Administrators manage the platform only: they have no wallet, personal keys,
// personal usage or organization membership.
func TestAdministratorsManagePlatformOnly(t *testing.T) {
	e := setupEnv(t)
	user := e.register(t, "platformuser")

	_, err := e.llm.Wallet(e.platformAdmin.ID)
	requireCode(t, err, "admin_personal_forbidden")
	_, err = e.llm.CreateToken(e.platformAdmin, 0, service.TokenInput{Name: "Platform key"}, testMeta)
	requireCode(t, err, "forbidden")
	_, err = e.llm.CreateUserToken(e.platformAdmin, service.TokenInput{Name: "Admin key"}, testMeta)
	requireCode(t, err, "admin_personal_forbidden")
	_, err = e.llm.ListUserTokens(e.platformAdmin)
	requireCode(t, err, "admin_personal_forbidden")
	_, _, err = e.llm.PersonalUsage(e.platformAdmin, "", 1, 20)
	requireCode(t, err, "admin_personal_forbidden")
	_, err = e.llm.PersonalOverview(e.platformAdmin, "7d")
	requireCode(t, err, "admin_personal_forbidden")

	// Administrators cannot apply for, join or browse organizations.
	_, err = e.apps.Create(e.platformAdmin, "Admin Org", "should be rejected", testMeta)
	requireCode(t, err, "admin_personal_forbidden")
	_, err = e.orgs.JoinByCode(e.platformAdmin, "invite-code-1234", testMeta)
	requireCode(t, err, "admin_personal_forbidden")

	org, err := e.admin.CreateOrganization(e.platformAdmin, "Existing Org", "", user.ID, testMeta)
	require.NoError(t, err)
	_, _, err = e.orgs.Access(e.platformAdmin.ID, org.ID)
	requireCode(t, err, "admin_personal_forbidden")

	// Admins cannot own organizations or be added as members.
	_, err = e.admin.CreateOrganization(e.platformAdmin, "Admin Owned", "", e.platformAdmin.ID, testMeta)
	requireCode(t, err, "owner_admin")
	err = e.admin.AddMember(e.platformAdmin, org.ID, e.platformAdmin.ID, model.OrgRoleMember, nil, testMeta)
	requireCode(t, err, "user_admin")

	// An account that still belongs to an organization cannot be promoted.
	err = e.admin.SetUserRole(e.platformAdmin, user.ID, model.RoleAdmin, testMeta)
	requireCode(t, err, "staff_has_organizations")

	// A pending application from an account that became an administrator is not
	// approved; after demotion the same application can proceed.
	applicant := e.register(t, "platformapplicant")
	application, err := e.apps.Create(applicant, "Applicant Org", "", testMeta)
	require.NoError(t, err)
	require.NoError(t, e.admin.SetUserRole(e.platformAdmin, applicant.ID, model.RoleAdmin, testMeta))
	_, err = e.apps.Review(e.platformAdmin, application.ID, true, "", testMeta)
	requireCode(t, err, "admin_personal_forbidden")
	require.NoError(t, e.admin.SetUserRole(e.platformAdmin, applicant.ID, model.RoleNormal, testMeta))
	approved, err := e.apps.Review(e.platformAdmin, application.ID, true, "", testMeta)
	require.NoError(t, err)
	require.Equal(t, model.ApplicationStatusApproved, approved.Status)
}

// Operations staff run the platform like administrators, but they never take
// part in the tenant side and cannot assign staff roles.
func TestOperatorRolePermissions(t *testing.T) {
	e := setupEnv(t)
	operator := e.register(t, "opsuser")
	require.NoError(t, e.admin.SetUserRole(e.platformAdmin, operator.ID, model.RoleOpsAdmin, testMeta))
	require.NoError(t, e.db.First(operator, operator.ID).Error)
	require.Equal(t, model.RoleOpsAdmin, operator.Role)
	require.True(t, operator.IsStaff())
	require.False(t, operator.IsAdmin(), "operators are staff, not administrators")

	users, total, err := e.admin.ListUsers(operator, "", 1, 20)
	require.NoError(t, err)
	require.GreaterOrEqual(t, total, int64(2))
	require.NotEmpty(t, users)

	// Only the platform administrator assigns staff roles.
	requireCode(t, e.admin.SetUserRole(operator, e.platformAdmin.ID, model.RoleNormal, testMeta), "forbidden")

	// Operations staff never apply to, join or use the tenant side.
	_, err = e.apps.Create(operator, "Ops Org", "", testMeta)
	requireCode(t, err, "admin_personal_forbidden")
	_, err = e.orgs.JoinByCode(operator, "invite-code-1234", testMeta)
	requireCode(t, err, "admin_personal_forbidden")
	_, err = e.llm.CreateUserToken(operator, service.TokenInput{Name: "Ops key"}, testMeta)
	requireCode(t, err, "admin_personal_forbidden")

	// Operations staff run the announcement board.
	active, err := e.announcements.Create(operator, service.AnnouncementInput{
		Title: "Maintenance", Body: "Tonight at 22:00", Level: "warning",
		Status: model.AnnouncementStatusPublished, DismissRule: model.AnnouncementDismissNever,
		Pinned: true,
	}, testMeta)
	require.NoError(t, err)
	require.Equal(t, model.AnnouncementStatusPublished, active.Status)
	require.NotNil(t, active.PublishedAt)
	require.Equal(t, model.AnnouncementDismissNever, active.DismissRule)
	require.True(t, active.Pinned)

	// A new notice starts pending and stays out of the user-facing list until
	// it is published or its scheduled publish time arrives.
	draft, err := e.announcements.Create(operator, service.AnnouncementInput{Title: "Draft", Body: "Not yet visible"}, testMeta)
	require.NoError(t, err)
	require.Equal(t, model.AnnouncementStatusPending, draft.Status)
	require.Nil(t, draft.PublishedAt, "a pending draft has no publish time")
	require.Equal(t, model.AnnouncementDismissNever, draft.DismissRule, "a dismissed notice stays hidden by default")
	require.False(t, draft.Pinned)

	items, err := e.announcements.ListActive()
	require.NoError(t, err)
	require.Len(t, items, 1)
	require.Equal(t, "Maintenance", items[0].Title)
	require.True(t, items[0].Pinned)

	// A notice with a future publish time is pending and stays out of the active
	// list, even when it is marked as pinned.
	later := time.Now().Add(time.Hour)
	_, err = e.announcements.Create(operator, service.AnnouncementInput{
		Title: "Scheduled", Body: "Publishes later", PublishAt: &later, Pinned: true,
	}, testMeta)
	require.NoError(t, err)
	items, err = e.announcements.ListActive()
	require.NoError(t, err)
	require.Len(t, items, 1, "scheduled notices are hidden")
	require.Equal(t, "Maintenance", items[0].Title)

	// A pending notice whose publish time has passed is live without an
	// operator action.
	pastPublish := time.Now().Add(-2 * time.Hour)
	due, err := e.announcements.Create(operator, service.AnnouncementInput{
		Title: "Due", Body: "Publish time has passed", PublishAt: &pastPublish,
	}, testMeta)
	require.NoError(t, err)
	require.Equal(t, model.AnnouncementStatusPending, due.Status)
	items, err = e.announcements.ListActive()
	require.NoError(t, err)
	require.Len(t, items, 2, "the scheduled publish time publishes the notice")
	require.Equal(t, "Maintenance", items[0].Title)
	require.Equal(t, "Due", items[1].Title)
	require.NoError(t, e.announcements.Delete(operator, due.ID, testMeta))

	// The system announcement center lists only published notices: the pending
	// draft and the future-scheduled notice stay out of it.
	history, err := e.announcements.ListHistory(1, 1)
	require.NoError(t, err)
	require.False(t, history.HasMore)
	require.Len(t, history.Items, 1)
	require.Equal(t, "Maintenance", history.Items[0].Title)

	all, err := e.announcements.ListAll(operator)
	require.NoError(t, err)
	require.Len(t, all, 3)

	// Editing keeps the stored state; publishing, withdrawing and hiding are
	// explicit actions.
	updated, err := e.announcements.Update(operator, draft.ID, service.AnnouncementInput{Title: "Draft", Body: "Now ready"}, testMeta)
	require.NoError(t, err)
	require.Equal(t, model.AnnouncementStatusPending, updated.Status)
	published, err := e.announcements.SetStatus(operator, draft.ID, model.AnnouncementStatusPublished, testMeta)
	require.NoError(t, err)
	require.Equal(t, model.AnnouncementStatusPublished, published.Status)
	require.NotNil(t, published.PublishedAt)
	pinnedNotice, err := e.announcements.SetPinned(operator, draft.ID, true, testMeta)
	require.NoError(t, err)
	require.True(t, pinnedNotice.Pinned)
	unpinnedNotice, err := e.announcements.SetPinned(operator, draft.ID, false, testMeta)
	require.NoError(t, err)
	require.False(t, unpinnedNotice.Pinned)
	withdrawn, err := e.announcements.SetStatus(operator, draft.ID, model.AnnouncementStatusPending, testMeta)
	require.NoError(t, err)
	require.Nil(t, withdrawn.PublishedAt, "withdrawing drops the publish time")
	hiddenItem, err := e.announcements.SetStatus(operator, draft.ID, model.AnnouncementStatusHidden, testMeta)
	require.NoError(t, err)
	require.Equal(t, model.AnnouncementStatusHidden, hiddenItem.Status)
	_, err = e.announcements.SetStatus(operator, draft.ID, model.AnnouncementStatusPublished, testMeta)
	require.NoError(t, err)

	require.NoError(t, e.announcements.Delete(operator, active.ID, testMeta))
	items, err = e.announcements.ListActive()
	require.NoError(t, err)
	require.Len(t, items, 1)
	require.Equal(t, "Draft", items[0].Title)

	// Regular users neither read the full board nor write to it.
	reader := e.register(t, "announcementreader")
	_, err = e.announcements.ListAll(reader)
	requireCode(t, err, "forbidden")
	_, err = e.announcements.Create(reader, service.AnnouncementInput{Title: "Nope", Body: "Nope"}, testMeta)
	requireCode(t, err, "forbidden")
	_, err = e.announcements.SetPinned(reader, draft.ID, true, testMeta)
	requireCode(t, err, "forbidden")

	// Validation is enforced server-side.
	_, err = e.announcements.Create(operator, service.AnnouncementInput{Title: "", Body: "Body"}, testMeta)
	requireCode(t, err, "invalid_title")
	_, err = e.announcements.Create(operator, service.AnnouncementInput{Title: "Title", Body: ""}, testMeta)
	requireCode(t, err, "invalid_body")
	_, err = e.announcements.Create(operator, service.AnnouncementInput{Title: "Title", Body: "Body", Level: "loud"}, testMeta)
	requireCode(t, err, "invalid_level")
	_, err = e.announcements.Create(operator, service.AnnouncementInput{Title: "Title", Body: "Body", DismissRule: "sometimes"}, testMeta)
	requireCode(t, err, "invalid_dismiss_rule")
	_, err = e.announcements.Create(operator, service.AnnouncementInput{Title: "Title", Body: "Body", Status: "loud"}, testMeta)
	requireCode(t, err, "invalid_status")
	_, err = e.announcements.SetStatus(operator, draft.ID, "loud", testMeta)
	requireCode(t, err, "invalid_status")
	_, err = e.announcements.SetPinned(operator, 999999, true, testMeta)
	requireCode(t, err, "not_found")
	_, err = e.announcements.Update(operator, 999999, service.AnnouncementInput{Title: "Title", Body: "Body"}, testMeta)
	requireCode(t, err, "not_found")

	var entry model.AuditLog
	require.NoError(t, e.db.Where("action = ?", "announcement.create").First(&entry).Error)
}

// Staff recharge wallets directly and attach an optional payment voucher. The
// voucher is stored as bytes and only exposed again to staff.
func TestStaffRechargeWithVoucher(t *testing.T) {
	e := setupEnv(t)
	operator := e.register(t, "opscashier")
	require.NoError(t, e.admin.SetUserRole(e.platformAdmin, operator.ID, model.RoleOpsAdmin, testMeta))
	require.NoError(t, e.db.First(operator, operator.ID).Error)
	payee := e.register(t, "rechargee")
	bystander := e.register(t, "rechargebystander")

	png := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 13}
	voucher := "data:image/png;base64," + base64.StdEncoding.EncodeToString(png)

	balance, err := e.llm.RechargeUser(operator, payee.ID, service.RechargeInput{
		AmountMicros: 5 * service.MicrosPerCNY, Note: "WeChat transfer", Voucher: voucher, VoucherName: "../receipt.png",
	}, testMeta)
	require.NoError(t, err)
	require.Equal(t, 5*service.MicrosPerCNY, balance)

	records, err := e.llm.ListWalletRecords(operator, model.WalletOwnerUser, payee.ID)
	require.NoError(t, err)
	require.Len(t, records, 1)
	require.True(t, records[0].HasVoucher)
	require.Equal(t, "receipt.png", records[0].VoucherName, "the voucher name is stripped of path separators")
	require.Equal(t, "WeChat transfer", records[0].Note)

	mime, name, data, err := e.llm.RechargeVoucher(operator, records[0].ID)
	require.NoError(t, err)
	require.Equal(t, "image/png", mime)
	require.Equal(t, "receipt.png", name)
	require.Equal(t, png, data)

	// A top-up without a voucher is allowed too.
	balance, err = e.llm.RechargeUser(operator, payee.ID, service.RechargeInput{AmountMicros: service.MicrosPerCNY, Note: "Cash"}, testMeta)
	require.NoError(t, err)
	require.Equal(t, 6*service.MicrosPerCNY, balance)

	// Validation: positive amount, required note, approved image types only.
	_, err = e.llm.RechargeUser(operator, payee.ID, service.RechargeInput{AmountMicros: 0, Note: "zero"}, testMeta)
	requireCode(t, err, "invalid_amount")
	_, err = e.llm.RechargeUser(operator, payee.ID, service.RechargeInput{AmountMicros: service.MicrosPerCNY}, testMeta)
	requireCode(t, err, "note_required")
	_, err = e.llm.RechargeUser(operator, payee.ID, service.RechargeInput{
		AmountMicros: service.MicrosPerCNY, Note: "bad voucher", Voucher: "data:text/html;base64,PHNjcmlwdD4=",
	}, testMeta)
	requireCode(t, err, "invalid_voucher")
	_, err = e.llm.RechargeUser(operator, 999999, service.RechargeInput{AmountMicros: service.MicrosPerCNY, Note: "missing"}, testMeta)
	requireCode(t, err, "not_found")

	// Only staff may recharge or inspect vouchers.
	_, err = e.llm.RechargeUser(bystander, payee.ID, service.RechargeInput{AmountMicros: service.MicrosPerCNY, Note: "sneaky"}, testMeta)
	requireCode(t, err, "forbidden")
	_, err = e.llm.ListWalletRecords(bystander, model.WalletOwnerUser, payee.ID)
	requireCode(t, err, "forbidden")
	_, _, _, err = e.llm.RechargeVoucher(bystander, records[0].ID)
	requireCode(t, err, "forbidden")

	// Organization wallets use the same path.
	owner := e.register(t, "rechargeorgowner")
	org, err := e.admin.CreateOrganization(e.platformAdmin, "Recharge Org", "", owner.ID, testMeta)
	require.NoError(t, err)
	orgBalance, err := e.llm.RechargeOrg(operator, org.ID, service.RechargeInput{AmountMicros: 20 * service.MicrosPerCNY, Note: "annual invoice"}, testMeta)
	require.NoError(t, err)
	require.Equal(t, 20*service.MicrosPerCNY, orgBalance)
	orgRecords, err := e.llm.ListWalletRecords(operator, model.WalletOwnerOrg, org.ID)
	require.NoError(t, err)
	require.Len(t, orgRecords, 1)
	require.False(t, orgRecords[0].HasVoucher)
	_, _, _, err = e.llm.RechargeVoucher(operator, orgRecords[0].ID)
	requireCode(t, err, "not_found")

	// The staff-wide recharge history lists every wallet, newest first, and
	// resolves the owner and the cashier for the management screen.
	all, total, err := e.llm.ListAllWalletRecords(operator, service.WalletRecordFilter{Page: 1, PageSize: 20})
	require.NoError(t, err)
	require.Equal(t, int64(3), total)
	require.Len(t, all, 3)
	require.Equal(t, "annual invoice", all[0].Note)
	require.Equal(t, model.WalletOwnerOrg, all[0].OwnerType)
	require.Equal(t, org.ID, all[0].OwnerID)
	require.Equal(t, "Recharge Org", all[0].OwnerName)
	require.Equal(t, operator.DisplayName, all[0].CreatedByName)
	require.Equal(t, "rechargee", all[2].OwnerUsername)

	userOnly, userTotal, err := e.llm.ListAllWalletRecords(operator, service.WalletRecordFilter{OwnerType: model.WalletOwnerUser, Page: 1, PageSize: 20})
	require.NoError(t, err)
	require.Equal(t, int64(2), userTotal)
	require.Len(t, userOnly, 2)
	require.Equal(t, "WeChat transfer", userOnly[1].Note)
	require.True(t, userOnly[1].HasVoucher)

	searched, searchTotal, err := e.llm.ListAllWalletRecords(operator, service.WalletRecordFilter{Search: "wechat", Page: 1, PageSize: 20})
	require.NoError(t, err)
	require.Equal(t, int64(1), searchTotal)
	require.Len(t, searched, 1)
	require.Equal(t, payee.ID, searched[0].OwnerID)

	firstPage, pageTotal, err := e.llm.ListAllWalletRecords(operator, service.WalletRecordFilter{Page: 1, PageSize: 2})
	require.NoError(t, err)
	require.Equal(t, int64(3), pageTotal)
	require.Len(t, firstPage, 2)
	secondPage, _, err := e.llm.ListAllWalletRecords(operator, service.WalletRecordFilter{Page: 2, PageSize: 2})
	require.NoError(t, err)
	require.Len(t, secondPage, 1)
	require.Equal(t, payee.ID, secondPage[0].OwnerID)

	_, _, err = e.llm.ListAllWalletRecords(bystander, service.WalletRecordFilter{Page: 1, PageSize: 20})
	requireCode(t, err, "forbidden")

	var entry model.AuditLog
	require.NoError(t, e.db.Where("action = ? AND metadata::jsonb->>'has_voucher' = ?", "recharge.user", "true").First(&entry).Error)
	require.Contains(t, entry.Metadata, "has_voucher")
	require.NotContains(t, entry.Metadata, base64.StdEncoding.EncodeToString(png), "voucher bytes must never reach the audit log")
}

// A channel saved under a different deployment secret must fail with a
// distinct, actionable error instead of a generic upstream failure.
func TestChatRejectsUndecryptableChannelCredential(t *testing.T) {
	e := setupEnv(t)
	sealedBy, err := security.NewSecretBox(bytes.Repeat([]byte("a"), 32))
	require.NoError(t, err)
	sealed, err := sealedBy.Seal("sk-test-upstream")
	require.NoError(t, err)

	svc := service.NewLLMService(e.db, e.audit, e.orgs, e.settings, bytes.Repeat([]byte("b"), 32), time.Second, 7.2)
	channel := &model.Channel{
		ID:              1,
		BaseURL:         "http://127.0.0.1:1/v1",
		APIKeyEncrypted: sealed,
		Status:          model.ResourceStatusActive,
	}
	item := &model.Model{Name: "test-model", Status: model.ResourceStatusActive}

	_, err = svc.Chat(context.Background(), channel, item, []service.ChatMessage{{Role: "user", Content: "hi"}}, 16, service.ChatOptions{})
	requireCode(t, err, "channel_credential_invalid")
}

// Anthropic-compatible channels receive POST /v1/messages with the system
// prompt in a separate field, consecutive same-role turns merged, and an
// x-api-key header. Usage maps to the OpenAI token fields, and call logs record
// the routed channel, latency and status for successful and failed attempts.
func TestAnthropicChannelChatAndCallLog(t *testing.T) {
	e := setupEnv(t)

	var gotPath, gotKey, gotVersion string
	var gotBody map[string]any
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotKey = r.Header.Get("x-api-key")
		gotVersion = r.Header.Get("anthropic-version")
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"model":"claude-test","content":[{"type":"text","text":"hello from claude"}],"usage":{"input_tokens":12,"output_tokens":7,"cache_read_input_tokens":4,"cache_creation_input_tokens":2}}`)
	}))
	defer upstream.Close()

	channel, err := e.llm.CreateChannel(e.platformAdmin, service.ChannelInput{
		Name: "Anthropic upstream", Provider: "anthropic", Protocol: "anthropic", BaseURL: upstream.URL, APIKey: "sk-ant-test", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	created, err := e.llm.CreateModel(e.platformAdmin, service.ModelInput{
		Name: "claude-test", DisplayName: "Claude Test",
		InputPrice: 1, OutputPrice: 2, Currency: "CNY", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	linkModels(t, e, channel, created.ID)

	var storedChannel model.Channel
	require.NoError(t, e.db.First(&storedChannel, channel.ID).Error)
	var storedModel model.Model
	require.NoError(t, e.db.First(&storedModel, created.ID).Error)

	result, err := e.llm.Chat(context.Background(), &storedChannel, &storedModel, []service.ChatMessage{
		{Role: "system", Content: "Be brief"},
		{Role: "user", Content: "hi"},
		{Role: "user", Content: "again"},
	}, 32, service.ChatOptions{})
	require.NoError(t, err)
	require.Equal(t, "/v1/messages", gotPath)
	require.Equal(t, "sk-ant-test", gotKey)
	require.Equal(t, "2023-06-01", gotVersion)
	require.Equal(t, "claude-test", gotBody["model"])
	// The Claude converter may send the system prompt either as a plain string
	// or as text content blocks; both are accepted by the Messages API.
	system, ok := gotBody["system"].([]any)
	require.True(t, ok)
	require.Len(t, system, 1)
	systemBlock, ok := system[0].(map[string]any)
	require.True(t, ok)
	require.Equal(t, "text", systemBlock["type"])
	require.Equal(t, "Be brief", systemBlock["text"])
	require.Equal(t, float64(32), gotBody["max_tokens"])
	turns, ok := gotBody["messages"].([]any)
	require.True(t, ok)
	require.Len(t, turns, 1)
	first, ok := turns[0].(map[string]any)
	require.True(t, ok)
	require.Equal(t, "user", first["role"])
	require.Equal(t, "hi again", first["content"], "consecutive same-role turns merge")
	require.Equal(t, "hello from claude", result.Content)
	require.Equal(t, "claude-test", result.Model)
	require.Equal(t, service.ChatUsage{
		PromptTokens: 18, CompletionTokens: 7, TotalTokens: 25,
		CacheHitTokens: 4, CacheWriteTokens: 2,
	}, result.Usage)

	token := &model.APIToken{ID: 9999, UserID: e.platformAdmin.ID}
	plan, err := e.llm.PrepareCharge(token, &storedModel, 0)
	require.NoError(t, err)
	require.NoError(t, e.llm.SettleCharge(token, plan, &storedModel, result.Usage, service.CallTrace{
		RequestID:         "req_test_success",
		UpstreamRequestID: "upstream-request-1",
		ChannelID:         storedChannel.ID,
		ChannelName:       "Anthropic upstream",
		ChannelProvider:   "anthropic",
		LatencyMillis:     123,
		TTFTMillis:        80,
		E2EMillis:         240,
		HTTPStatus:        200,
		UpstreamStatus:    200,
		IsStream:          true,
		ClientIP:          "203.0.113.9",
		UserAgent:         "integration-test/1.0",
	}))

	var logged model.UsageLog
	require.NoError(t, e.db.Where("status = ?", service.CallStatusSuccess).Last(&logged).Error)
	require.Equal(t, e.platformAdmin.ID, logged.UserID)
	require.Equal(t, "req_test_success", logged.RequestID)
	require.Equal(t, "upstream-request-1", logged.UpstreamRequestID)
	require.Equal(t, storedModel.Name, logged.ModelName)
	require.Equal(t, storedModel.DisplayName, logged.ModelDisplayName)
	require.Equal(t, storedChannel.ID, logged.ChannelID)
	require.Equal(t, "Anthropic upstream", logged.ChannelName)
	require.Equal(t, "anthropic", logged.ChannelProvider)
	require.Equal(t, int64(123), logged.LatencyMillis)
	require.Equal(t, int64(80), logged.TTFTMillis)
	require.Equal(t, int64(240), logged.E2EMillis)
	require.InDelta(t, 160.0/7, logged.TPOTMillis, 0.0001)
	require.Equal(t, 4, logged.CacheHitTokens)
	require.Equal(t, 2, logged.CacheWriteTokens)
	require.Equal(t, 200, logged.HTTPStatus)
	require.Equal(t, 200, logged.UpstreamStatus)
	require.True(t, logged.IsStream)
	require.Equal(t, "203.0.113.9", logged.ClientIP)
	require.Equal(t, "integration-test/1.0", logged.UserAgent)
	require.Equal(t, int64(32), logged.CostMicros)
	require.Zero(t, logged.ChargedMicros)

	require.NoError(t, e.llm.RecordFailedCall(token, plan, &storedModel, service.CallTrace{
		ChannelID: storedChannel.ID, LatencyMillis: 45,
	}, "upstream_error"))
	var failed model.UsageLog
	require.NoError(t, e.db.Where("status = ?", service.CallStatusError).Last(&failed).Error)
	require.Equal(t, "upstream_error", failed.ErrorCode)
	require.Equal(t, int64(45), failed.LatencyMillis)
	require.Zero(t, failed.CostMicros)
	require.Zero(t, failed.ChargedMicros)

	// Requests refused before an upstream call are still attributed to the
	// caller and the model they asked for.
	require.NoError(t, e.llm.RecordRejectedCall(token, "unknown-model", "model_not_found", 404))
	var rejected model.UsageLog
	require.NoError(t, e.db.Where("error_code = ?", "model_not_found").Last(&rejected).Error)
	require.Equal(t, "unknown-model", rejected.ModelName)
	require.Zero(t, rejected.ModelID)
	require.Equal(t, e.platformAdmin.ID, rejected.UserID)
	require.Equal(t, token.ID, rejected.TokenID)
	require.Equal(t, service.CallStatusError, rejected.Status)
	require.Zero(t, rejected.CostMicros)
	require.Zero(t, rejected.ChargedMicros)
}

// Call payloads are stored separately from the call log, keyed by request id,
// only while administrators enable content storage. Operators and
// administrators can read them; ordinary users cannot.
func TestUsagePayloadStorageAndAccess(t *testing.T) {
	e := setupEnv(t)
	alice := e.register(t, "payloadalice")

	created, err := e.llm.CreateModel(e.platformAdmin, service.ModelInput{
		Name: "payload-model", DisplayName: "Payload Model",
		InputPrice: 1, OutputPrice: 2, Currency: "CNY", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	var item model.Model
	require.NoError(t, e.db.First(&item, created.ID).Error)
	token := &model.APIToken{ID: 9998, Name: "payload key", KeyPrefix: "sk-pay", UserID: e.platformAdmin.ID}

	plan, err := e.llm.PrepareCharge(token, &item, 0)
	require.NoError(t, err)
	require.NoError(t, e.llm.SettleCharge(token, plan, &item, service.ChatUsage{PromptTokens: 3, CompletionTokens: 2}, service.CallTrace{
		RequestID: "req_payload_1", ChannelID: 1, ChannelName: "Payload channel", ChannelProvider: "openai",
	}))
	var logged model.UsageLog
	require.NoError(t, e.db.Where("request_id = ?", "req_payload_1").First(&logged).Error)

	// Disabled by default: nothing is written and the detail is unavailable.
	require.False(t, e.settings.StoreRequestPayloads())
	require.NoError(t, e.llm.SaveUsagePayload("req_disabled", `{"messages":[]}`, `{"content":"hi"}`, false))
	var count int64
	require.NoError(t, e.db.Model(&model.UsagePayload{}).Count(&count).Error)
	require.Zero(t, count)
	_, err = e.llm.UsagePayload(e.platformAdmin, logged.ID)
	requireCode(t, err, "payload_not_found")

	// Enabling the setting is persisted and survives a fresh service instance.
	view, err := e.settings.Update(e.platformAdmin, service.SettingsInput{
		DefaultMaxOrgs: 3, TrialDailyLimit: 100, TrialRPM: 30, StoreRequestPayloads: true,
	}, testMeta)
	require.NoError(t, err)
	require.True(t, view.StoreRequestPayloads)
	require.True(t, e.llm.RequestPayloadStorageEnabled())
	reloaded := service.NewSettingsService(e.db, e.audit, 3, 100, 30, false, 24*time.Hour, 7*24*time.Hour, time.Minute)
	require.True(t, reloaded.StoreRequestPayloads())

	require.NoError(t, e.llm.SaveUsagePayload("req_payload_1", `{"model":"payload-model"}`, `{"content":"hello"}`, true))
	var payload model.UsagePayload
	require.NoError(t, e.db.Where("request_id = ?", "req_payload_1").First(&payload).Error)
	require.Equal(t, `{"model":"payload-model"}`, payload.Input)
	require.Equal(t, `{"content":"hello"}`, payload.Output)
	require.True(t, payload.Stream)
	require.False(t, payload.InputTruncated)
	require.False(t, payload.OutputTruncated)

	// A duplicate request id keeps the first stored body.
	require.NoError(t, e.llm.SaveUsagePayload("req_payload_1", "replacement", "replacement", false))
	var kept model.UsagePayload
	require.NoError(t, e.db.Where("request_id = ?", "req_payload_1").First(&kept).Error)
	require.Equal(t, `{"model":"payload-model"}`, kept.Input)

	// Only staff can read prompt and completion content.
	_, err = e.llm.UsagePayload(alice, logged.ID)
	requireCode(t, err, "forbidden")
	detail, err := e.llm.UsagePayload(e.platformAdmin, logged.ID)
	require.NoError(t, err)
	require.Equal(t, "req_payload_1", detail.RequestID)
	require.Equal(t, `{"content":"hello"}`, detail.Output)
	_, err = e.llm.UsagePayload(e.platformAdmin, logged.ID+1000)
	requireCode(t, err, "not_found")

	// A row without a stored body reports a clear, non-secret error.
	require.NoError(t, e.llm.SettleCharge(token, plan, &item, service.ChatUsage{PromptTokens: 1}, service.CallTrace{RequestID: "req_no_payload"}))
	var noPayload model.UsageLog
	require.NoError(t, e.db.Where("request_id = ?", "req_no_payload").First(&noPayload).Error)
	_, err = e.llm.UsagePayload(e.platformAdmin, noPayload.ID)
	requireCode(t, err, "payload_not_found")

	// The staff usage list marks rows whose payload can be opened; the
	// personal list never advertises a detail affordance.
	views, _, err := e.llm.AdminUsage(e.platformAdmin, "", 0, 0, 1, 100)
	require.NoError(t, err)
	var listed *service.UsageView
	for i := range views {
		if views[i].RequestID == "req_payload_1" {
			listed = &views[i]
		}
	}
	require.NotNil(t, listed)
	require.True(t, listed.HasPayload)
	require.Equal(t, "Payload channel", listed.ChannelName)
	require.Equal(t, "openai", listed.ChannelProvider)

	// Oversized bodies are bounded and flagged instead of failing the insert.
	oversized := strings.Repeat("x", (4<<20)+64)
	require.NoError(t, e.llm.SaveUsagePayload("req_truncated", oversized, "out", false))
	var truncated model.UsagePayload
	require.NoError(t, e.db.Where("request_id = ?", "req_truncated").First(&truncated).Error)
	require.True(t, truncated.InputTruncated)
	require.Equal(t, len(oversized), truncated.InputBytes)
	require.LessOrEqual(t, len(truncated.Input), 4<<20)

	// Disabling storage stops new payloads immediately but leaves old rows.
	_, err = e.settings.Update(e.platformAdmin, service.SettingsInput{
		DefaultMaxOrgs: 3, TrialDailyLimit: 100, TrialRPM: 30, StoreRequestPayloads: false,
	}, testMeta)
	require.NoError(t, err)
	require.False(t, e.llm.RequestPayloadStorageEnabled())
	require.NoError(t, e.llm.SaveUsagePayload("req_after_disable", "in", "out", false))
	var afterCount int64
	require.NoError(t, e.db.Model(&model.UsagePayload{}).Where("request_id = ?", "req_after_disable").Count(&afterCount).Error)
	require.Zero(t, afterCount)
	_, err = e.llm.UsagePayload(e.platformAdmin, logged.ID)
	require.NoError(t, err, "existing payloads remain readable after the setting is turned off")
}

// The gateway forwards the client's output budget instead of the old 512/2048
// token cap, and returns the provider's message unchanged (including tool
// calls) so answers are not silently truncated in shape or length.
func TestOpenAIChatForwardsClientOutputBudget(t *testing.T) {
	e := setupEnv(t)

	var gotBody map[string]any
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/v1/chat/completions", r.URL.Path)
		require.Equal(t, "Bearer sk-openai", r.Header.Get("Authorization"))
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"model":"upstream-model","choices":[{"index":0,"message":{"role":"assistant","content":"pong","tool_calls":[{"id":"call_1","type":"function","function":{"name":"lookup","arguments":"{\"q\":\"x\"}"}}]},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":3,"completion_tokens":2,"total_tokens":5}}`)
	}))
	defer upstream.Close()

	channel, err := e.llm.CreateChannel(e.platformAdmin, service.ChannelInput{
		Name: "OpenAI upstream", Provider: "openai", BaseURL: upstream.URL + "/v1", APIKey: "sk-openai", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	created, err := e.llm.CreateModel(e.platformAdmin, service.ModelInput{
		Name: "openai-model", DisplayName: "OpenAI Model",
		InputPrice: 1, OutputPrice: 2, Currency: "CNY", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	linkModels(t, e, channel, created.ID)

	var storedChannel model.Channel
	require.NoError(t, e.db.First(&storedChannel, channel.ID).Error)
	var storedModel model.Model
	require.NoError(t, e.db.First(&storedModel, created.ID).Error)

	maxTokens := uint(8192)
	request := &dto.GeneralOpenAIRequest{
		Model:     "client-chosen-name",
		Messages:  []dto.Message{{Role: "user", Content: "ping"}},
		MaxTokens: &maxTokens,
	}
	result, err := e.llm.ChatWithRequest(context.Background(), &storedChannel, &storedModel, request)
	require.NoError(t, err)
	require.Equal(t, float64(8192), gotBody["max_tokens"], "the client output budget is forwarded unchanged")
	require.Equal(t, false, gotBody["stream"])
	require.Equal(t, "openai-model", gotBody["model"], "the routed catalog name replaces the client model")
	require.Equal(t, "pong", result.Content)
	require.Equal(t, model.ChannelProviderOpenAI, storedChannel.Provider)
	require.Equal(t, service.ChatUsage{PromptTokens: 3, CompletionTokens: 2, TotalTokens: 5}, result.Usage)
	require.Equal(t, http.StatusOK, result.UpstreamStatus)
	require.NotNil(t, result.Response)
	require.Len(t, result.Response.Choices, 1)
	require.Equal(t, "tool_calls", result.Response.Choices[0].FinishReason)
	var toolCalls []struct {
		Function struct {
			Name      string `json:"name"`
			Arguments string `json:"arguments"`
		} `json:"function"`
	}
	require.NoError(t, json.Unmarshal(result.Response.Choices[0].Message.ToolCalls, &toolCalls))
	require.Len(t, toolCalls, 1)
	require.Equal(t, "lookup", toolCalls[0].Function.Name)

	// Pre-flight billing estimates must use the client's budget, not a small
	// legacy cap, otherwise long answers would be under-reserved.
	require.GreaterOrEqual(t, e.llm.EstimateTokensForRequest(&storedModel, request), 8192)
	// Traffic-control TPM reserves only the prompt before the call so a small
	// request with a large output ceiling can still pass a low TPM limit.
	require.Less(t, e.llm.EstimatePromptTokensForRequest(request), 100)
	require.LessOrEqual(t, e.llm.EstimatePromptTokensForRequest(request), e.llm.EstimateTokensForRequest(&storedModel, request))
}

// A Gemini-compatible channel receives the native generateContent URL and
// header, and its response is translated back into an OpenAI completion.
func TestGeminiChannelChatConvertsRequestAndResponse(t *testing.T) {
	e := setupEnv(t)

	var gotPath, gotKey string
	var gotBody map[string]any
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotKey = r.Header.Get("x-goog-api-key")
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"candidates":[{"content":{"role":"model","parts":[{"text":"hello from gemini"}]},"finishReason":"STOP","index":0}],"usageMetadata":{"promptTokenCount":9,"candidatesTokenCount":4,"totalTokenCount":13}}`)
	}))
	defer upstream.Close()

	channel, err := e.llm.CreateChannel(e.platformAdmin, service.ChannelInput{
		Name: "Gemini upstream", Provider: "gemini", Protocol: "gemini", BaseURL: upstream.URL, APIKey: "gemini-key", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	created, err := e.llm.CreateModel(e.platformAdmin, service.ModelInput{
		Name: "gemini-test", DisplayName: "Gemini Test",
		InputPrice: 1, OutputPrice: 2, Currency: "CNY", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	_, err = e.llm.UpdateChannel(e.platformAdmin, channel.ID, service.ChannelInput{
		Name: channel.Name, Provider: channel.Provider, Protocol: channel.Protocol, BaseURL: channel.BaseURL, Status: channel.Status,
		ModelLinks: []service.ChannelModelInput{{
			ModelID: created.ID, UpstreamModel: "gemini-vendor-name",
		}},
	}, testMeta)
	require.NoError(t, err)

	var storedChannel model.Channel
	require.NoError(t, e.db.First(&storedChannel, channel.ID).Error)
	var storedModel model.Model
	require.NoError(t, e.db.First(&storedModel, created.ID).Error)

	result, err := e.llm.ChatWithRequest(context.Background(), &storedChannel, &storedModel, &dto.GeneralOpenAIRequest{
		Model:    "gemini-test",
		Messages: []dto.Message{{Role: "user", Content: "ping"}},
	})
	require.NoError(t, err)
	require.Equal(t, "/v1beta/models/gemini-vendor-name:generateContent", gotPath)
	require.Equal(t, "gemini-key", gotKey)
	require.NotContains(t, gotBody, "model", "Gemini carries the model in the URL, not the body")
	contents, ok := gotBody["contents"].([]any)
	require.True(t, ok)
	require.Len(t, contents, 1)
	first, ok := contents[0].(map[string]any)
	require.True(t, ok)
	parts, ok := first["parts"].([]any)
	require.True(t, ok)
	require.Len(t, parts, 1)
	part, ok := parts[0].(map[string]any)
	require.True(t, ok)
	require.Equal(t, "ping", part["text"])
	require.Equal(t, "hello from gemini", result.Content)
	require.Equal(t, "gemini-test", result.Model)
	require.Equal(t, service.ChatUsage{PromptTokens: 9, CompletionTokens: 4, TotalTokens: 13}, result.Usage)
}

// collectStreamChunks decodes the OpenAI chunks emitted by ChatStream.
func collectStreamChunks(t *testing.T, payloads [][]byte) []map[string]any {
	t.Helper()
	chunks := make([]map[string]any, 0, len(payloads))
	for _, payload := range payloads {
		var chunk map[string]any
		require.NoError(t, json.Unmarshal(payload, &chunk))
		chunks = append(chunks, chunk)
	}
	return chunks
}

func streamChunkContent(t *testing.T, chunks []map[string]any) string {
	t.Helper()
	var text strings.Builder
	for _, chunk := range chunks {
		choices, ok := chunk["choices"].([]any)
		require.True(t, ok)
		for _, rawChoice := range choices {
			choice, ok := rawChoice.(map[string]any)
			require.True(t, ok)
			delta, ok := choice["delta"].(map[string]any)
			require.True(t, ok)
			if content, ok := delta["content"].(string); ok {
				text.WriteString(content)
			}
		}
	}
	return text.String()
}

// Streaming OpenAI requests are forwarded as SSE and every upstream chunk is
// relayed with usage aggregated for settlement.
func TestOpenAIStreamingChatConvertsAndAggregatesUsage(t *testing.T) {
	e := setupEnv(t)

	var gotBody map[string]any
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, ok := w.(http.Flusher)
		require.True(t, ok)
		for _, line := range []string{
			`data: {"id":"chatcmpl-1","object":"chat.completion.chunk","created":1,"model":"stream-model","choices":[{"index":0,"delta":{"role":"assistant","content":"Hel"}}]}`,
			``,
			`data: {"id":"chatcmpl-1","object":"chat.completion.chunk","created":1,"model":"stream-model","choices":[{"index":0,"delta":{"content":"lo"},"finish_reason":"stop"}]}`,
			``,
			`data: {"id":"chatcmpl-1","object":"chat.completion.chunk","created":1,"model":"stream-model","choices":[],"usage":{"prompt_tokens":5,"completion_tokens":2,"total_tokens":7,"prompt_tokens_details":{"cached_tokens":3,"cache_write_tokens":1}}}`,
			``,
			`data: [DONE]`,
			``,
		} {
			_, _ = io.WriteString(w, line+"\n")
			flusher.Flush()
		}
	}))
	defer upstream.Close()

	channel, err := e.llm.CreateChannel(e.platformAdmin, service.ChannelInput{
		Name: "Stream upstream", Provider: "openai", BaseURL: upstream.URL + "/v1", APIKey: "sk-stream", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	created, err := e.llm.CreateModel(e.platformAdmin, service.ModelInput{
		Name: "stream-model", DisplayName: "Stream Model",
		InputPrice: 1, OutputPrice: 2, Currency: "CNY", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	linkModels(t, e, channel, created.ID)

	var storedChannel model.Channel
	require.NoError(t, e.db.First(&storedChannel, channel.ID).Error)
	var storedModel model.Model
	require.NoError(t, e.db.First(&storedModel, created.ID).Error)

	stream := true
	var emitted [][]byte
	result, err := e.llm.ChatStream(context.Background(), &storedChannel, &storedModel, &dto.GeneralOpenAIRequest{
		Model:         "stream-model",
		Messages:      []dto.Message{{Role: "user", Content: "ping"}},
		Stream:        &stream,
		StreamOptions: &dto.StreamOptions{IncludeUsage: true},
	}, func(payload []byte) error {
		emitted = append(emitted, append([]byte(nil), payload...))
		return nil
	})
	require.NoError(t, err)
	require.Equal(t, true, gotBody["stream"])
	streamOptions, ok := gotBody["stream_options"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, true, streamOptions["include_usage"])
	require.Equal(t, "Hello", result.Content)
	require.Equal(t, service.ChatUsage{
		PromptTokens: 5, CompletionTokens: 2, TotalTokens: 7,
		CacheHitTokens: 3, CacheWriteTokens: 1,
	}, result.Usage)
	require.False(t, result.FirstTokenAt.IsZero(), "streaming records when the first token arrived")
	require.Equal(t, http.StatusOK, result.UpstreamStatus)

	chunks := collectStreamChunks(t, emitted)
	require.NotEmpty(t, chunks)
	require.Equal(t, "Hello", streamChunkContent(t, chunks))
	usageChunks := 0
	for _, chunk := range chunks {
		if usage, ok := chunk["usage"].(map[string]any); ok && usage != nil {
			usageChunks++
			require.Equal(t, float64(7), usage["total_tokens"])
		}
	}
	require.Equal(t, 1, usageChunks, "the upstream usage chunk is forwarded exactly once")
}

// Streaming call logs record TTFT from the first output token, end-to-end
// duration, TPOT and prompt-cache usage without counting role-only frames.
func TestTokenStreamCallLogRecordsPerformanceAndCacheMetrics(t *testing.T) {
	e := setupEnv(t)
	user := e.register(t, "metrics_caller")
	tokenView, err := e.llm.CreateUserToken(user, service.TokenInput{Name: "Metrics key"}, testMeta)
	require.NoError(t, err)
	_, err = e.llm.AdjustUserBalance(e.platformAdmin, user.ID, 10*service.MicrosPerCNY, "metrics top-up", testMeta)
	require.NoError(t, err)

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, ok := w.(http.Flusher)
		require.True(t, ok)
		write := func(lines ...string) {
			for _, line := range lines {
				_, _ = io.WriteString(w, line+"\n")
				flusher.Flush()
			}
		}
		// The role-only frame arrives immediately and must not stop the TTFT clock.
		write(`data: {"id":"chatcmpl-metrics","object":"chat.completion.chunk","created":1,"model":"metrics-model","choices":[{"index":0,"delta":{"role":"assistant"}}]}`, ``)
		time.Sleep(40 * time.Millisecond)
		write(`data: {"id":"chatcmpl-metrics","object":"chat.completion.chunk","created":1,"model":"metrics-model","choices":[{"index":0,"delta":{"content":"Hel"}}]}`, ``)
		time.Sleep(20 * time.Millisecond)
		write(
			`data: {"id":"chatcmpl-metrics","object":"chat.completion.chunk","created":1,"model":"metrics-model","choices":[{"index":0,"delta":{"content":"lo"},"finish_reason":"stop"}]}`,
			``,
			`data: {"id":"chatcmpl-metrics","object":"chat.completion.chunk","created":1,"model":"metrics-model","choices":[],"usage":{"prompt_tokens":10,"completion_tokens":4,"total_tokens":14,"prompt_tokens_details":{"cached_tokens":6,"cache_write_tokens":2}}}`,
			``,
			`data: [DONE]`,
			``,
		)
	}))
	defer upstream.Close()

	channel, err := e.llm.CreateChannel(e.platformAdmin, service.ChannelInput{
		Name: "Metrics upstream", Provider: "openai", BaseURL: upstream.URL + "/v1", APIKey: "sk-metrics", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	created, err := e.llm.CreateModel(e.platformAdmin, service.ModelInput{
		Name: "metrics-model", DisplayName: "Metrics Model",
		InputPrice: 1, OutputPrice: 2, Currency: "CNY", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	linkModels(t, e, channel, created.ID)

	cfg := e.config
	cfg.EncryptionKey = []byte("test-secret")
	cfg.CSRFSecret = []byte("test-csrf-secret")
	cfg.ChatTimeout = 10 * time.Second
	cfg.ChatRPM = 30
	cfg.USDToCNYRate = 7.2
	handler := portalapi.New(cfg, e.db).Handler()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/chat/completions", strings.NewReader(
		`{"model":"metrics-model","stream":true,"messages":[{"role":"user","content":"hello"}]}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+tokenView.Key)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), "Hel")

	var entry model.UsageLog
	require.NoError(t, e.db.Where("user_id = ?", user.ID).Order("id DESC").First(&entry).Error)
	require.Equal(t, service.CallStatusSuccess, entry.Status)
	assert.True(t, entry.IsStream)
	assert.GreaterOrEqual(t, entry.TTFTMillis, int64(30), "TTFT waits for the first content token")
	assert.GreaterOrEqual(t, entry.E2EMillis, entry.TTFTMillis)
	assert.GreaterOrEqual(t, entry.E2EMillis-entry.TTFTMillis, int64(10))
	assert.Positive(t, entry.TPOTMillis)
	assert.Equal(t, 6, entry.CacheHitTokens)
	assert.Equal(t, 2, entry.CacheWriteTokens)
	assert.Equal(t, 10, entry.PromptTokens)
	assert.Equal(t, 4, entry.CompletionTokens)
}

// ChatCandidatesStream is the trial streaming path: it accepts a nil token for
// the public trial, forwards optional generation parameters and keeps streamed
// usage for the caller.
func TestTrialChatStreamCandidates(t *testing.T) {
	e := setupEnv(t)

	var gotBody map[string]any
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, ok := w.(http.Flusher)
		require.True(t, ok)
		for _, line := range []string{
			`data: {"id":"chatcmpl-trial","object":"chat.completion.chunk","created":1,"model":"trial-stream","choices":[{"index":0,"delta":{"role":"assistant","content":"Hel"}}]}`,
			``,
			`data: {"id":"chatcmpl-trial","object":"chat.completion.chunk","created":1,"model":"trial-stream","choices":[{"index":0,"delta":{"content":"lo"},"finish_reason":"stop"}]}`,
			``,
			`data: {"id":"chatcmpl-trial","object":"chat.completion.chunk","created":1,"model":"trial-stream","choices":[],"usage":{"prompt_tokens":5,"completion_tokens":2,"total_tokens":7}}`,
			``,
			`data: [DONE]`,
			``,
		} {
			_, _ = io.WriteString(w, line+"\n")
			flusher.Flush()
		}
	}))
	defer upstream.Close()

	channel, err := e.llm.CreateChannel(e.platformAdmin, service.ChannelInput{
		Name: "Trial stream upstream", Provider: "openai", BaseURL: upstream.URL + "/v1", APIKey: "sk-trial-stream", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	created, err := e.llm.CreateModel(e.platformAdmin, service.ModelInput{
		Name: "trial-stream", DisplayName: "Trial Stream",
		InputPrice: 1, OutputPrice: 2, Currency: "CNY", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	linkModels(t, e, channel, created.ID)
	var storedModel model.Model
	require.NoError(t, e.db.First(&storedModel, created.ID).Error)

	temperature := 0.4
	var emitted [][]byte
	result, served, _, attempts, err := e.llm.ChatCandidatesStream(
		context.Background(),
		nil,
		[]model.Model{storedModel},
		[]service.ChatMessage{{Role: "user", Content: "ping"}},
		0,
		service.ChatOptions{Temperature: &temperature},
		func(payload []byte) error {
			emitted = append(emitted, append([]byte(nil), payload...))
			return nil
		},
	)
	require.NoError(t, err)
	require.NotNil(t, served)
	require.Equal(t, 1, attempts)
	require.Equal(t, true, gotBody["stream"])
	streamOptions, ok := gotBody["stream_options"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, true, streamOptions["include_usage"])
	require.Equal(t, temperature, gotBody["temperature"])
	require.NotContains(t, gotBody, "max_tokens", "unset trial parameters stay absent")
	require.Equal(t, "Hello", result.Content)
	require.Equal(t, service.ChatUsage{PromptTokens: 5, CompletionTokens: 2, TotalTokens: 7}, result.Usage)

	chunks := collectStreamChunks(t, emitted)
	require.Equal(t, "Hello", streamChunkContent(t, chunks))

	invalidTemperature := 2.5
	_, _, _, _, err = e.llm.ChatCandidatesStream(
		context.Background(),
		nil,
		[]model.Model{storedModel},
		[]service.ChatMessage{{Role: "user", Content: "ping"}},
		0,
		service.ChatOptions{Temperature: &invalidTemperature},
		func([]byte) error { return nil },
	)
	requireCode(t, err, "invalid_temperature")
}

// Claude streaming events are converted into OpenAI chunks and the Claude
// input/output token counts are aggregated for billing.
func TestClaudeStreamingChatConvertsAndAggregatesUsage(t *testing.T) {
	e := setupEnv(t)

	var gotPath string
	var gotBody map[string]any
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, ok := w.(http.Flusher)
		require.True(t, ok)
		for _, line := range []string{
			`event: message_start`,
			`data: {"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"claude-stream","content":[],"usage":{"input_tokens":4,"output_tokens":0}}}`,
			``,
			`event: content_block_start`,
			`data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
			``,
			`event: content_block_delta`,
			`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Hello"}}`,
			``,
			`event: content_block_delta`,
			`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":" world"}}`,
			``,
			`event: content_block_stop`,
			`data: {"type":"content_block_stop","index":0}`,
			``,
			`event: message_delta`,
			`data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":2}}`,
			``,
			`event: message_stop`,
			`data: {"type":"message_stop"}`,
			``,
		} {
			_, _ = io.WriteString(w, line+"\n")
			flusher.Flush()
		}
	}))
	defer upstream.Close()

	channel, err := e.llm.CreateChannel(e.platformAdmin, service.ChannelInput{
		Name: "Claude stream upstream", Provider: "anthropic", Protocol: "anthropic", BaseURL: upstream.URL, APIKey: "sk-ant-stream", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	created, err := e.llm.CreateModel(e.platformAdmin, service.ModelInput{
		Name: "claude-stream", DisplayName: "Claude Stream",
		InputPrice: 1, OutputPrice: 2, Currency: "CNY", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	linkModels(t, e, channel, created.ID)

	var storedChannel model.Channel
	require.NoError(t, e.db.First(&storedChannel, channel.ID).Error)
	var storedModel model.Model
	require.NoError(t, e.db.First(&storedModel, created.ID).Error)

	stream := true
	var emitted [][]byte
	result, err := e.llm.ChatStream(context.Background(), &storedChannel, &storedModel, &dto.GeneralOpenAIRequest{
		Model:    "claude-stream",
		Messages: []dto.Message{{Role: "user", Content: "ping"}},
		Stream:   &stream,
	}, func(payload []byte) error {
		emitted = append(emitted, append([]byte(nil), payload...))
		return nil
	})
	require.NoError(t, err)
	require.Equal(t, "/v1/messages", gotPath)
	require.Equal(t, true, gotBody["stream"])
	// The Messages API requires max_tokens; the channel default is used when
	// the client does not send one.
	require.Equal(t, float64(8192), gotBody["max_tokens"])
	require.Equal(t, "Hello world", result.Content)
	require.Equal(t, service.ChatUsage{PromptTokens: 4, CompletionTokens: 2, TotalTokens: 6}, result.Usage)

	chunks := collectStreamChunks(t, emitted)
	require.Equal(t, "Hello world", streamChunkContent(t, chunks))
}

// Gemini streaming uses the SSE generateContent endpoint and its usage
// metadata is mapped back to OpenAI token counts.
func TestGeminiStreamingChatConvertsAndAggregatesUsage(t *testing.T) {
	e := setupEnv(t)

	var gotPath string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, ok := w.(http.Flusher)
		require.True(t, ok)
		for _, line := range []string{
			`data: {"candidates":[{"content":{"role":"model","parts":[{"text":"Gemini stream"}]},"finishReason":"STOP","index":0}],"usageMetadata":{"promptTokenCount":3,"candidatesTokenCount":2,"totalTokenCount":5}}`,
			``,
			`data: [DONE]`,
			``,
		} {
			_, _ = io.WriteString(w, line+"\n")
			flusher.Flush()
		}
	}))
	defer upstream.Close()

	channel, err := e.llm.CreateChannel(e.platformAdmin, service.ChannelInput{
		Name: "Gemini stream upstream", Provider: "gemini", Protocol: "gemini", BaseURL: upstream.URL, APIKey: "gemini-stream-key", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	created, err := e.llm.CreateModel(e.platformAdmin, service.ModelInput{
		Name: "gemini-stream", DisplayName: "Gemini Stream",
		InputPrice: 1, OutputPrice: 2, Currency: "CNY", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	linkModels(t, e, channel, created.ID)

	var storedChannel model.Channel
	require.NoError(t, e.db.First(&storedChannel, channel.ID).Error)
	var storedModel model.Model
	require.NoError(t, e.db.First(&storedModel, created.ID).Error)

	stream := true
	var emitted [][]byte
	result, err := e.llm.ChatStream(context.Background(), &storedChannel, &storedModel, &dto.GeneralOpenAIRequest{
		Model:    "gemini-stream",
		Messages: []dto.Message{{Role: "user", Content: "ping"}},
		Stream:   &stream,
	}, func(payload []byte) error {
		emitted = append(emitted, append([]byte(nil), payload...))
		return nil
	})
	require.NoError(t, err)
	require.Equal(t, "/v1beta/models/gemini-stream:streamGenerateContent", gotPath)
	require.Equal(t, "Gemini stream", result.Content)
	require.Equal(t, service.ChatUsage{PromptTokens: 3, CompletionTokens: 2, TotalTokens: 5}, result.Usage)
	require.Equal(t, "Gemini stream", streamChunkContent(t, collectStreamChunks(t, emitted)))
}

// A downstream disconnect stops forwarding but still returns the usage of the
// tokens the provider already produced, so the caller can bill them.
func TestStreamDisconnectReportsPartialUsage(t *testing.T) {
	e := setupEnv(t)

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, ok := w.(http.Flusher)
		require.True(t, ok)
		for _, line := range []string{
			`data: {"id":"chatcmpl-1","object":"chat.completion.chunk","created":1,"model":"stream-model","choices":[{"index":0,"delta":{"content":"Hel"}}]}`,
			``,
			`data: {"id":"chatcmpl-1","object":"chat.completion.chunk","created":1,"model":"stream-model","choices":[{"index":0,"delta":{"content":"lo"},"finish_reason":"stop"}]}`,
			``,
		} {
			_, _ = io.WriteString(w, line+"\n")
			flusher.Flush()
		}
	}))
	defer upstream.Close()

	channel, err := e.llm.CreateChannel(e.platformAdmin, service.ChannelInput{
		Name: "Disconnect upstream", Provider: "openai", BaseURL: upstream.URL + "/v1", APIKey: "sk-disconnect", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	created, err := e.llm.CreateModel(e.platformAdmin, service.ModelInput{
		Name: "stream-model", DisplayName: "Stream Model",
		InputPrice: 1, OutputPrice: 2, Currency: "CNY", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	linkModels(t, e, channel, created.ID)

	var storedChannel model.Channel
	require.NoError(t, e.db.First(&storedChannel, channel.ID).Error)
	var storedModel model.Model
	require.NoError(t, e.db.First(&storedModel, created.ID).Error)

	stream := true
	emitted := 0
	result, err := e.llm.ChatStream(context.Background(), &storedChannel, &storedModel, &dto.GeneralOpenAIRequest{
		Model:    "stream-model",
		Messages: []dto.Message{{Role: "user", Content: "ping"}},
		Stream:   &stream,
	}, func(payload []byte) error {
		emitted++
		return errors.New("client disconnected")
	})
	require.Error(t, err)
	require.Equal(t, 1, emitted, "forwarding stops at the first failed write")
	require.NotNil(t, result)
	require.Equal(t, "Hel", result.Content)
	require.Positive(t, result.Usage.PromptTokens)
	require.Positive(t, result.Usage.CompletionTokens, "text produced before the disconnect is billable")
	require.Equal(t, result.Usage.PromptTokens+result.Usage.CompletionTokens, result.Usage.TotalTokens)
}

// Model health probes record one measurement per model per minute without
// billing, and the summary reports nearest-rank p95/p99 plus a status derived
// from the last fifteen minutes.
func TestModelProbeHealth(t *testing.T) {
	e := setupEnv(t)

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"model":"probe-model","choices":[{"message":{"role":"assistant","content":"pong"}}],"usage":{"prompt_tokens":2,"completion_tokens":1,"total_tokens":3}}`)
	}))
	defer upstream.Close()
	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":{"message":"boom"}}`, http.StatusInternalServerError)
	}))
	defer failing.Close()

	channel, err := e.llm.CreateChannel(e.platformAdmin, service.ChannelInput{
		Name: "Probe upstream", Provider: "openai", BaseURL: upstream.URL, APIKey: "sk-probe", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	healthy, err := e.llm.CreateModel(e.platformAdmin, service.ModelInput{
		Name: "probe-model", DisplayName: "Probe Model",
		InputPrice: 1, OutputPrice: 2, Currency: "CNY", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	linkModels(t, e, channel, healthy.ID)

	require.NoError(t, e.llm.ProbeModel(context.Background(), healthy.ID))
	// A second probe in the same minute must not create a duplicate row.
	require.NoError(t, e.llm.ProbeModel(context.Background(), healthy.ID))

	var recorded []model.ModelProbe
	require.NoError(t, e.db.Where("model_id = ?", healthy.ID).Find(&recorded).Error)
	require.Len(t, recorded, 1)
	require.True(t, recorded[0].Success)
	require.Empty(t, recorded[0].ErrorClass)
	require.GreaterOrEqual(t, recorded[0].LatencyMS, int64(0))
	require.Equal(t, channel.ID, recorded[0].ChannelID)

	empty, err := e.llm.ModelHealth(healthy.ID, "1h")
	require.NoError(t, err)
	require.Equal(t, "operational", empty.Status)
	require.Equal(t, int64(1), empty.Samples)
	require.Equal(t, int64(1), empty.SuccessSamples)
	require.NotNil(t, empty.LastSuccessAt)
	require.Len(t, empty.Series, 1)

	// The channel detail view aggregates the channel and keeps one row per
	// model, including its own series.
	channelHealth, err := e.llm.ChannelHealth(e.platformAdmin, channel.ID, "1h")
	require.NoError(t, err)
	require.Equal(t, channel.ID, channelHealth.ChannelID)
	require.Equal(t, "operational", channelHealth.Status)
	require.Equal(t, int64(1), channelHealth.Samples)
	require.Len(t, channelHealth.Series, 1)
	require.Len(t, channelHealth.Models, 1)
	require.Equal(t, healthy.ID, channelHealth.Models[0].ModelID)
	require.Equal(t, "Probe Model", channelHealth.Models[0].DisplayName)
	require.Equal(t, "operational", channelHealth.Models[0].Health.Status)
	require.Len(t, channelHealth.Models[0].Health.Series, 1)

	// The monitoring view returns every channel the caller can manage and the
	// same per-model detail.
	monitor, err := e.llm.MonitorHealth(e.platformAdmin, "1h")
	require.NoError(t, err)
	require.Equal(t, "1h", monitor.Window)
	require.GreaterOrEqual(t, monitor.Samples, int64(1))
	require.GreaterOrEqual(t, monitor.ChannelCount, 1)
	require.GreaterOrEqual(t, monitor.ModelCount, 1)
	var monitored *service.ChannelHealthView
	for i := range monitor.Channels {
		if monitor.Channels[i].ChannelID == channel.ID {
			monitored = &monitor.Channels[i]
			break
		}
	}
	require.NotNil(t, monitored)
	require.Len(t, monitored.Models, 1)
	require.Equal(t, "operational", monitored.Models[0].Health.Status)

	// Health views are platform-admin only and reject unsupported windows.
	outsider := e.register(t, "probeoutsider")
	_, err = e.llm.ChannelHealth(outsider, channel.ID, "1h")
	requireCode(t, err, "forbidden")
	_, err = e.llm.MonitorHealth(outsider, "1h")
	requireCode(t, err, "forbidden")
	_, err = e.llm.ChannelHealth(e.platformAdmin, 999999, "1h")
	requireCode(t, err, "not_found")
	_, err = e.llm.ChannelHealth(e.platformAdmin, channel.ID, "90d")
	requireCode(t, err, "invalid_health_window")
	_, err = e.llm.MonitorHealth(e.platformAdmin, "90d")
	requireCode(t, err, "invalid_health_window")

	// An upstream HTTP failure is still a successful measurement: it is stored
	// with one of the fixed error classes and never leaks the upstream body.
	failChannel, err := e.llm.CreateChannel(e.platformAdmin, service.ChannelInput{
		Name: "Broken upstream", Provider: "openai", BaseURL: failing.URL, APIKey: "sk-broken", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	failingModel, err := e.llm.CreateModel(e.platformAdmin, service.ModelInput{
		Name: "probe-broken", DisplayName: "Broken Model",
		InputPrice: 1, OutputPrice: 2, Currency: "CNY", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	linkModels(t, e, failChannel, failingModel.ID)
	require.NoError(t, e.llm.ProbeModel(context.Background(), failingModel.ID))

	var failed model.ModelProbe
	require.NoError(t, e.db.Where("model_id = ?", failingModel.ID).First(&failed).Error)
	require.False(t, failed.Success)
	require.Equal(t, "http_error", failed.ErrorClass)
	failedHealth, err := e.llm.ModelHealth(failingModel.ID, "1h")
	require.NoError(t, err)
	require.Equal(t, "outage", failedHealth.Status)
	require.Zero(t, failedHealth.SuccessSamples)
	require.Zero(t, failedHealth.SuccessRate)
	require.Equal(t, int64(1), failedHealth.Samples)

	// Percentiles use the nearest-rank method over successful probes.
	base := time.Now().UTC().Truncate(time.Minute)
	percentileModel, err := e.llm.CreateModel(e.platformAdmin, service.ModelInput{
		Name: "probe-percentile", DisplayName: "Percentile Model",
		InputPrice: 1, OutputPrice: 2, Currency: "CNY", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	linkModels(t, e, channel, percentileModel.ID)
	seeded := make([]model.ModelProbe, 0, 100)
	for i := 0; i < 100; i++ {
		seeded = append(seeded, model.ModelProbe{
			ModelID:    percentileModel.ID,
			ChannelID:  channel.ID,
			MeasuredAt: base.Add(-time.Duration(i) * time.Minute),
			LatencyMS:  int64(i + 1),
			Success:    true,
		})
	}
	require.NoError(t, e.db.Create(&seeded).Error)

	health, err := e.llm.ModelHealth(percentileModel.ID, "6h")
	require.NoError(t, err)
	require.Equal(t, "operational", health.Status)
	require.Equal(t, int64(100), health.Samples)
	require.Equal(t, int64(100), health.SuccessSamples)
	require.InDelta(t, 1.0, health.SuccessRate, 0.0001)
	require.InDelta(t, 50.5, health.AvgLatencyMS, 0.0001)
	require.InDelta(t, 95.0, health.P95LatencyMS, 0.0001)
	require.InDelta(t, 99.0, health.P99LatencyMS, 0.0001)
	require.GreaterOrEqual(t, len(health.Series), 20, "six-hour window buckets probes into five-minute points")
	require.LessOrEqual(t, len(health.Series), 21)
	var seriesSamples int64
	for _, point := range health.Series {
		seriesSamples += point.Samples
		require.GreaterOrEqual(t, point.Samples, int64(1))
		require.LessOrEqual(t, point.Samples, int64(5))
	}
	require.Equal(t, int64(100), seriesSamples)

	// Pointing a model at a different upstream name resets its history.
	renamed, err := e.llm.UpdateModel(e.platformAdmin, percentileModel.ID, service.ModelInput{
		Name: "probe-percentile-renamed", DisplayName: "Percentile Model",
		Currency: "CNY", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	require.Equal(t, "probe-percentile-renamed", renamed.Name)
	var history int64
	require.NoError(t, e.db.Model(&model.ModelProbe{}).Where("model_id = ?", percentileModel.ID).Count(&history).Error)
	require.Zero(t, history)

	// Recent success drives the status: 14 of 15 recent probes is degraded.
	degradedModel, err := e.llm.CreateModel(e.platformAdmin, service.ModelInput{
		Name: "probe-degraded", DisplayName: "Degraded Model",
		InputPrice: 1, OutputPrice: 2, Currency: "CNY", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	linkModels(t, e, channel, degradedModel.ID)
	for i := 0; i < 15; i++ {
		require.NoError(t, e.db.Create(&model.ModelProbe{
			ModelID:    degradedModel.ID,
			ChannelID:  channel.ID,
			MeasuredAt: base.Add(-time.Duration(i) * time.Minute),
			LatencyMS:  int64(100 + i),
			Success:    i != 14,
		}).Error)
	}
	degraded, err := e.llm.ModelHealth(degradedModel.ID, "1h")
	require.NoError(t, err)
	require.Equal(t, "degraded", degraded.Status)
	require.Equal(t, int64(15), degraded.Samples)
	require.Equal(t, int64(14), degraded.SuccessSamples)

	// A model with no probes is unknown rather than unhealthy.
	unknownModel, err := e.llm.CreateModel(e.platformAdmin, service.ModelInput{
		Name: "probe-unknown", DisplayName: "Unknown Model",
		InputPrice: 1, OutputPrice: 2, Currency: "CNY", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	unknown, err := e.llm.ModelHealth(unknownModel.ID, "1h")
	require.NoError(t, err)
	require.Equal(t, "unknown", unknown.Status)
	require.Zero(t, unknown.Samples)
	require.Empty(t, unknown.Series)
	require.Nil(t, unknown.LastMeasuredAt)

	// Non-platform or missing models and unsupported windows are rejected.
	legacy := model.Model{
		Scope: model.ResourceScopeOrg, OrganizationID: 1,
		Name: "legacy-probe", NameKey: "legacy-probe", DisplayName: "Legacy Probe",
		Currency: "CNY", Status: model.ResourceStatusActive,
	}
	require.NoError(t, e.db.Create(&legacy).Error)
	_, err = e.llm.ModelHealth(legacy.ID, "1h")
	requireCode(t, err, "model_not_found")
	_, err = e.llm.ModelHealth(999999, "1h")
	requireCode(t, err, "model_not_found")
	_, err = e.llm.ModelHealth(healthy.ID, "90d")
	requireCode(t, err, "invalid_health_window")

	// Deleting a model removes its measurement history.
	require.NoError(t, e.llm.ProbeModel(context.Background(), unknownModel.ID))
	require.NoError(t, e.llm.DeleteModel(e.platformAdmin, unknownModel.ID, testMeta))
	var remaining int64
	require.NoError(t, e.db.Model(&model.ModelProbe{}).Where("model_id = ?", unknownModel.ID).Count(&remaining).Error)
	require.Zero(t, remaining)
}

func TestModelSeriesManagement(t *testing.T) {
	e := setupEnv(t)
	outsider := e.register(t, "seriesoutsider")

	// Series management is administrator-only.
	_, err := e.llm.CreateModelSeries(outsider, service.SeriesInput{Name: "Nope"}, testMeta)
	requireCode(t, err, "forbidden")

	series, err := e.llm.CreateModelSeries(e.platformAdmin, service.SeriesInput{
		Name: "DeepSeek", Description: "DeepSeek family", SortOrder: 1,
	}, testMeta)
	require.NoError(t, err)
	_, err = e.llm.CreateModelSeries(e.platformAdmin, service.SeriesInput{Name: " deepseek "}, testMeta)
	requireCode(t, err, "series_name_taken")

	created, err := e.llm.CreateModel(e.platformAdmin, service.ModelInput{
		SeriesID: series.ID, Name: "deepseek-chat",
		DisplayName: "DeepSeek Chat", InputPrice: 1, OutputPrice: 2,
		RPM: 60, TPM: 120000, Currency: "CNY", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	require.Equal(t, series.ID, created.SeriesID)
	require.Equal(t, "DeepSeek", created.SeriesName)

	listed, err := e.llm.ListModels(e.platformAdmin)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	require.Equal(t, "DeepSeek", listed[0].SeriesName)

	// The public catalog carries the series and the rate limits the plaza uses
	// to filter and sort models.
	channel, err := e.llm.CreateChannel(e.platformAdmin, service.ChannelInput{
		Name: "series-upstream", Provider: "openai", BaseURL: "https://upstream.invalid",
		APIKey: "sk-series", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	linkModels(t, e, channel, created.ID)
	catalog, err := e.llm.ListCatalog()
	require.NoError(t, err)
	require.Len(t, catalog, 1)
	require.Equal(t, series.ID, catalog[0].SeriesID)
	require.Equal(t, "DeepSeek", catalog[0].SeriesName)
	require.Equal(t, model.ChannelProviderOpenAI, catalog[0].ProviderCategory)
	require.Equal(t, 60, catalog[0].RPM)
	require.Equal(t, 120000, catalog[0].TPM)
	detail, _, _, err := e.llm.CatalogModel(created.ID)
	require.NoError(t, err)
	require.Equal(t, "DeepSeek", detail.SeriesName)
	require.Equal(t, 60, detail.RPM)
	require.Equal(t, 120000, detail.TPM)

	seriesList, err := e.llm.ListModelSeries(e.platformAdmin)
	require.NoError(t, err)
	require.Len(t, seriesList, 1)
	require.Equal(t, int64(1), seriesList[0].ModelCount)

	// The model plaza fetches series through a public endpoint; counts cover
	// only active platform models served by active channels.
	publicSeries, err := e.llm.ListPublicModelSeries()
	require.NoError(t, err)
	require.Len(t, publicSeries, 1)
	require.Equal(t, series.ID, publicSeries[0].ID)
	require.Equal(t, "DeepSeek", publicSeries[0].Name)
	require.Equal(t, int64(1), publicSeries[0].ModelCount)

	// Assigning a missing series is rejected.
	_, err = e.llm.CreateModel(e.platformAdmin, service.ModelInput{
		SeriesID: 999999, Name: "deepseek-reasoner",
		DisplayName: "DeepSeek Reasoner", InputPrice: 1, OutputPrice: 2,
		Currency: "CNY", Status: "active",
	}, testMeta)
	requireCode(t, err, "series_not_found")

	// A model can be detached by clearing its series.
	detached, err := e.llm.UpdateModel(e.platformAdmin, created.ID, service.ModelInput{
		SeriesID: 0, Name: "deepseek-chat",
		DisplayName: "DeepSeek Chat", InputPrice: 1, OutputPrice: 2,
		Currency: "CNY", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	require.Zero(t, detached.SeriesID)
	require.Empty(t, detached.SeriesName)

	// Deleting a series keeps its models and clears the reference.
	_, err = e.llm.UpdateModel(e.platformAdmin, created.ID, service.ModelInput{
		SeriesID: series.ID, Name: "deepseek-chat",
		DisplayName: "DeepSeek Chat", InputPrice: 1, OutputPrice: 2,
		Currency: "CNY", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	require.NoError(t, e.llm.DeleteModelSeries(e.platformAdmin, series.ID, testMeta))
	var stored model.Model
	require.NoError(t, e.db.First(&stored, created.ID).Error)
	require.Zero(t, stored.SeriesID)
	var remaining int64
	require.NoError(t, e.db.Model(&model.ModelSeries{}).Count(&remaining).Error)
	require.Zero(t, remaining)
}

func TestSettingsUsageAndOverview(t *testing.T) {
	e := setupEnv(t)
	alice := e.register(t, "statsalice")
	bob := e.register(t, "statsbob")
	outsider := e.register(t, "statsoutsider")

	// The administrator can change global limits and the values take effect
	// for organization creation immediately.
	require.Equal(t, int64(3), e.settings.MaxOrgs())
	view, err := e.settings.Update(e.platformAdmin, service.SettingsInput{
		DefaultMaxOrgs: 5, TrialDailyLimit: 50, TrialRPM: 60,
	}, testMeta)
	require.NoError(t, err)
	require.Equal(t, int64(5), view.DefaultMaxOrgs)
	require.Equal(t, int64(5), e.settings.MaxOrgs())
	require.Equal(t, 50, e.settings.TrialDailyLimit())
	require.Equal(t, 60, e.settings.TrialRPM())

	reloaded := service.NewSettingsService(e.db, e.audit, 3, 100, 30, false, 24*time.Hour, 7*24*time.Hour, time.Minute)
	require.Equal(t, int64(5), reloaded.MaxOrgs())
	require.Equal(t, 50, reloaded.TrialDailyLimit())

	// Branding is public display data, editable by platform staff whose role
	// carries the branding menu, and survives a fresh service instance.
	require.Equal(t, "组织门户", e.settings.Branding().PlatformNameZh)
	branding, err := e.settings.UpdateBranding(e.platformAdmin, service.BrandingInput{
		PlatformNameZh: "联通算力",
		PlatformNameEn: "Unicom Compute",
		LogoURL:        "https://cdn.example.com/logo.png",
		Copyright:      "© {year} {name}",
	}, testMeta)
	require.NoError(t, err)
	require.Equal(t, "联通算力", branding.PlatformNameZh)
	require.Equal(t, "https://cdn.example.com/logo.png", branding.LogoURL)
	require.Equal(t, branding.PlatformNameEn, service.NewSettingsService(e.db, e.audit, 3, 100, 30, false, 24*time.Hour, 7*24*time.Hour, time.Minute).Branding().PlatformNameEn)
	_, err = e.settings.UpdateBranding(alice, service.BrandingInput{PlatformNameEn: "Nope"}, testMeta)
	requireCode(t, err, "forbidden")
	_, err = e.settings.UpdateBranding(e.platformAdmin, service.BrandingInput{}, testMeta)
	requireCode(t, err, "invalid_branding_name")
	_, err = e.settings.UpdateBranding(e.platformAdmin, service.BrandingInput{PlatformNameEn: "Org", LogoURL: "javascript:alert(1)"}, testMeta)
	requireCode(t, err, "invalid_branding_logo")

	// Administrators tune which menus each configurable role sees. The platform
	// administrator always keeps every admin menu, keys outside a role's area are
	// rejected, and the matrix survives a fresh service instance.
	require.Contains(t, e.settings.MenuPermissionsForRole(model.RoleNormal), service.MenuPersonalOverview)
	require.Contains(t, e.settings.MenuPermissionsForRole(model.RoleOpsAdmin), service.MenuAdminOverview)
	require.NotContains(t, e.settings.MenuPermissionsForRole(model.RoleOpsAdmin), "admin.model_comparison")
	require.Contains(t, e.settings.MenuPermissionsForRole(model.RoleOpsAdmin), service.MenuAdminBranding)
	require.Contains(t, e.settings.MenuPermissionsForRole(model.RoleOpsAdmin), service.MenuAdminOpsSettings)
	require.Contains(t, e.settings.MenuPermissionsForRole(model.RoleOpsAdmin), service.MenuAdminAnnouncementSettings)
	require.Contains(t, e.settings.MenuPermissionsForRole(model.RoleOpsAdmin), service.MenuAdminSystemAlerts)
	require.NotContains(t, e.settings.MenuPermissionsForRole(model.RoleOpsAdmin), service.MenuAdminSettings)
	require.Contains(t, e.settings.MenuPermissionsForRole(model.RoleAdmin), service.MenuAdminPermissions)
	require.Contains(t, e.settings.OrgMenuPermissions(), service.MenuOrgMembers)
	require.True(t, e.settings.MenuAllowed(model.RoleAdmin, service.MenuAdminChannels))
	require.False(t, e.settings.MenuAllowed("root", service.MenuAdminChannels), "a retired role is not an alias for the administrator")

	matrix, err := e.settings.UpdateMenuPermissions(e.platformAdmin, map[string][]string{
		service.MenuRoleNormal:   {service.MenuPersonalOverview, service.MenuPersonalTokens},
		service.MenuRoleOrgAdmin: {service.MenuOrgOverview, service.MenuOrgQuota, service.MenuOrgUsage},
		service.MenuRoleOpsAdmin: {service.MenuAdminOverview, service.MenuAdminUsage},
	}, testMeta)
	require.NoError(t, err)
	require.Equal(t, []string{service.MenuPersonalOverview, service.MenuPersonalTokens}, matrix[service.MenuRoleNormal])
	require.Equal(t, []string{service.MenuOrgOverview, service.MenuOrgQuota, service.MenuOrgUsage}, matrix[service.MenuRoleOrgAdmin])
	require.Equal(t, []string{service.MenuAdminOverview, service.MenuAdminUsage}, matrix[service.MenuRoleOpsAdmin])
	require.True(t, e.settings.MenuAllowed(model.RoleOpsAdmin, service.MenuAdminUsage))
	require.False(t, e.settings.MenuAllowed(model.RoleOpsAdmin, service.MenuAdminChannels))
	require.True(t, e.settings.MenuAllowed(model.RoleAdmin, service.MenuAdminUsers), "the administrator is never locked out by the matrix")

	reloadedPermissions := service.NewSettingsService(e.db, e.audit, 3, 100, 30, false, 24*time.Hour, 7*24*time.Hour, time.Minute)
	require.Equal(t, matrix[service.MenuRoleNormal], reloadedPermissions.MenuPermissionsForRole(model.RoleNormal))
	require.Equal(t, matrix[service.MenuRoleOpsAdmin], reloadedPermissions.MenuPermissionsForRole(model.RoleOpsAdmin))
	require.Equal(t, matrix[service.MenuRoleOrgAdmin], reloadedPermissions.OrgMenuPermissions())
	adminMenus := reloadedPermissions.MenuPermissions()[service.MenuRoleAdmin]
	require.Contains(t, adminMenus, service.MenuAdminPermissions)
	require.Contains(t, adminMenus, service.MenuAdminChannels)

	// A matrix stored before the new operations menus existed keeps its chosen
	// entries and gains the newly introduced defaults once.
	require.NoError(t, e.db.Where("key = ?", "role_menu_permissions_version").Delete(&model.SystemSetting{}).Error)
	migratedPermissions := service.NewSettingsService(e.db, e.audit, 3, 100, 30, false, 24*time.Hour, 7*24*time.Hour, time.Minute)
	migratedOpsMenus := migratedPermissions.MenuPermissionsForRole(model.RoleOpsAdmin)
	require.Contains(t, migratedOpsMenus, service.MenuAdminUsage, "existing choices are preserved")
	require.Contains(t, migratedOpsMenus, service.MenuAdminOpsSettings)
	require.NotContains(t, migratedOpsMenus, "admin.model_comparison")
	require.Contains(t, migratedOpsMenus, service.MenuAdminAnnouncementSettings)

	// A matrix saved while model comparison was still an admin menu keeps its
	// other selections instead of falling back to defaults.
	legacyMatrix := `{"normal":["personal.overview","personal.wallet"],"org_admin":["org.overview"],"ops_admin":["admin.overview","admin.model_comparison"]}`
	require.NoError(t, e.db.Model(&model.SystemSetting{}).Where("key = ?", "role_menu_permissions").Update("value", legacyMatrix).Error)
	require.NoError(t, e.db.Create(&model.SystemSetting{Key: "role_menu_permissions_version", Value: "2"}).Error)
	legacyPermissions := service.NewSettingsService(e.db, e.audit, 3, 100, 30, false, 24*time.Hour, 7*24*time.Hour, time.Minute)
	// The merge adds every menu introduced since version 2, including the
	// traffic-control and BYOK menus, while the retired model-comparison entry is gone.
	require.ElementsMatch(t, []string{
		service.MenuAdminOverview,
		service.MenuAdminBranding,
		service.MenuAdminScheduling,
		service.MenuAdminTraffic,
		service.MenuAdminAudit,
		service.MenuAdminOpsSettings,
		service.MenuAdminAnnouncementSettings,
		service.MenuAdminSystemAlerts,
	}, legacyPermissions.MenuPermissionsForRole(model.RoleOpsAdmin))
	require.Contains(t, legacyPermissions.OrgMenuPermissions(), service.MenuOrgTraffic)
	require.ElementsMatch(t, []string{service.MenuPersonalOverview, service.MenuPersonalBYOK}, legacyPermissions.MenuPermissionsForRole(model.RoleNormal))

	_, err = e.settings.UpdateMenuPermissions(alice, map[string][]string{
		service.MenuRoleNormal: {}, service.MenuRoleOrgAdmin: {}, service.MenuRoleOpsAdmin: {},
	}, testMeta)
	requireCode(t, err, "forbidden")
	_, err = e.settings.UpdateMenuPermissions(e.platformAdmin, map[string][]string{
		service.MenuRoleNormal:   {service.MenuAdminUsers},
		service.MenuRoleOrgAdmin: {},
		service.MenuRoleOpsAdmin: {},
	}, testMeta)
	requireCode(t, err, "invalid_menu_permission")
	_, err = e.settings.UpdateMenuPermissions(e.platformAdmin, map[string][]string{
		service.MenuRoleNormal:   {service.MenuPersonalOverview, "personal.wallet"},
		service.MenuRoleOrgAdmin: {},
		service.MenuRoleOpsAdmin: {},
	}, testMeta)
	requireCode(t, err, "invalid_menu_permission")
	_, err = e.settings.UpdateMenuPermissions(e.platformAdmin, map[string][]string{
		service.MenuRoleNormal:   {},
		service.MenuRoleOrgAdmin: {},
	}, testMeta)
	requireCode(t, err, "invalid_menu_permission")
	_, err = e.settings.UpdateMenuPermissions(e.platformAdmin, map[string][]string{
		service.MenuRoleNormal:   {},
		service.MenuRoleOrgAdmin: {},
		service.MenuRoleOpsAdmin: {},
		"root":                   {},
	}, testMeta)
	requireCode(t, err, "invalid_menu_permission")
	require.False(t, e.settings.MenuAllowed(model.RoleNormal, service.MenuAdminUsers), "a rejected update must not change the stored matrix")
	require.Equal(t, matrix[service.MenuRoleOrgAdmin], e.settings.OrgMenuPermissions(), "a rejected update must not change the org matrix")
	var permissionAudit model.AuditLog
	require.NoError(t, e.db.Where("action = ?", "permissions.update").First(&permissionAudit).Error)

	_, err = e.settings.Update(alice, service.SettingsInput{
		DefaultMaxOrgs: 5, TrialDailyLimit: 50, TrialRPM: 60,
	}, testMeta)
	requireCode(t, err, "forbidden")
	_, err = e.settings.Update(e.platformAdmin, service.SettingsInput{
		DefaultMaxOrgs: 0, TrialDailyLimit: 50, TrialRPM: 60,
	}, testMeta)
	requireCode(t, err, "invalid_max_orgs")

	// Operations administrators share the operations settings page.
	operator := e.register(t, "statsoperator")
	require.NoError(t, e.admin.SetUserRole(e.platformAdmin, operator.ID, model.RoleOpsAdmin, testMeta))
	require.NoError(t, e.db.First(operator, operator.ID).Error)
	require.Equal(t, model.RoleOpsAdmin, operator.Role)
	require.False(t, e.settings.TrialRequireLogin(), "anonymous trial is allowed by default")
	staffView, err := e.settings.Update(e.platformAdmin, service.SettingsInput{
		DefaultMaxOrgs: 5, TrialDailyLimit: 50, TrialRPM: 60, TrialRequireLogin: true,
	}, testMeta)
	require.NoError(t, err)
	require.True(t, staffView.TrialRequireLogin)
	require.True(t, e.settings.TrialRequireLogin())
	opsView, err := e.settings.Update(operator, service.SettingsInput{
		DefaultMaxOrgs: 5, TrialDailyLimit: 40, TrialRPM: 30, TrialRequireLogin: false,
	}, testMeta)
	require.NoError(t, err)
	require.False(t, opsView.TrialRequireLogin)
	require.Equal(t, 40, e.settings.TrialDailyLimit())
	require.False(t, e.settings.TrialRequireLogin())

	_, err = e.llm.CreateChannel(e.platformAdmin, service.ChannelInput{
		Name: "stats-channel", Provider: "openai", BaseURL: "https://upstream.example/v1",
		APIKey: "sk-stats-test", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	statsModel, err := e.llm.CreateModel(e.platformAdmin, service.ModelInput{
		Name: "stats-model", DisplayName: "Stats Model",
		InputPrice: 1, OutputPrice: 2, Currency: "CNY", Status: "active",
	}, testMeta)
	require.NoError(t, err)

	org, err := e.admin.CreateOrganization(e.platformAdmin, "Stats Org", "", alice.ID, testMeta)
	require.NoError(t, err)
	require.NoError(t, e.db.Create(&model.OrganizationMember{
		OrganizationID: org.ID, UserID: bob.ID, Role: model.OrgRoleMember,
		Status: model.MemberStatusActive, JoinedAt: time.Now(),
	}).Error)

	now := time.Now().UTC()
	for index := 0; index < 3; index++ {
		require.NoError(t, e.db.Create(&model.UsageLog{
			// Personal calls are ranked by user_id; caller_user_id is not used.
			UserID: alice.ID, OrganizationID: 0, TokenID: 1, ModelID: statsModel.ID,
			ModelName: statsModel.Name, PromptTokens: 10, CompletionTokens: 5,
			CostMicros: 1000, ChargedMicros: int64(index) * 1000,
			BillingSource: service.BillingSourceUserBalance,
			CreatedAt:     now.Add(-time.Duration(index) * time.Hour),
		}).Error)
	}
	require.NoError(t, e.db.Create(&model.UsageLog{
		// Organization calls count toward organization rankings by organization_id.
		UserID: alice.ID, CallerUsername: alice.Username, OrganizationID: org.ID, OrganizationName: org.Name, TokenID: 2, ModelID: statsModel.ID,
		ModelName: statsModel.Name, PromptTokens: 20, CompletionTokens: 10,
		ChannelID: 1, ChannelName: "stats-channel", ChannelProvider: "openai",
		CostMicros: 2000, ChargedMicros: 2000, Status: "success",
		BillingSource: service.BillingSourceOrgBalance, CreatedAt: now,
	}).Error)

	// Personal usage and overview exclude organization calls.
	personal, total, err := e.llm.PersonalUsage(alice, "", 1, 20)
	require.NoError(t, err)
	require.Equal(t, int64(3), total)
	require.Len(t, personal, 3)
	page, pageTotal, err := e.llm.PersonalUsage(alice, "", 1, 2)
	require.NoError(t, err)
	require.Len(t, page, 2)
	require.Equal(t, int64(3), pageTotal)
	filtered, filteredTotal, err := e.llm.PersonalUsage(alice, "stats-mod", 1, 20)
	require.NoError(t, err)
	require.Len(t, filtered, 3)
	require.Equal(t, int64(3), filteredTotal)
	empty, emptyTotal, err := e.llm.PersonalUsage(alice, "missing", 1, 20)
	require.NoError(t, err)
	require.Empty(t, empty)
	require.Zero(t, emptyTotal)

	// The wallet lists the same personal calls only, never organization calls.
	wallet, err := e.llm.Wallet(alice.ID)
	require.NoError(t, err)
	require.Len(t, wallet.Usage, 3)
	for _, entry := range wallet.Usage {
		require.Zero(t, entry.OrganizationID)
	}

	overview, err := e.llm.PersonalOverview(alice, "7d")
	require.NoError(t, err)
	require.Equal(t, "7d", overview.Window)
	require.Equal(t, int64(3), overview.Calls)
	require.Equal(t, int64(30), overview.PromptTokens)
	require.Equal(t, int64(15), overview.CompletionTokens)
	require.Equal(t, int64(3000), overview.CostMicros)
	require.Equal(t, int64(3000), overview.ChargedMicros)
	require.Equal(t, int64(1), overview.DistinctModels)
	require.Len(t, overview.Series, 7)
	require.Len(t, overview.TopModels, 1)
	require.Equal(t, alice.BalanceMicros, overview.BalanceMicros)
	_, err = e.llm.PersonalOverview(alice, "1d")
	requireCode(t, err, "invalid_window")

	// Organization usage: managers see everything, members only their own.
	orgUsage, orgTotal, err := e.llm.OrgUsage(alice.ID, org.ID, "", 1, 20)
	require.NoError(t, err)
	require.Equal(t, int64(1), orgTotal)
	require.Len(t, orgUsage, 1)
	require.Equal(t, org.ID, orgUsage[0].OrganizationID)
	require.Equal(t, org.Name, orgUsage[0].OrganizationName)
	bobUsage, bobTotal, err := e.llm.OrgUsage(bob.ID, org.ID, "", 1, 20)
	require.NoError(t, err)
	require.Zero(t, bobTotal)
	require.Empty(t, bobUsage)
	_, _, err = e.llm.OrgUsage(outsider.ID, org.ID, "", 1, 20)
	requireCode(t, err, "not_org_member")

	orgOverview, err := e.llm.OrgOverview(alice.ID, org.ID, "30d")
	require.NoError(t, err)
	require.Equal(t, int64(1), orgOverview.Calls)
	require.Equal(t, int64(2000), orgOverview.CostMicros)
	require.Equal(t, int64(2), orgOverview.MemberCount)
	require.Equal(t, int64(0), orgOverview.UnitCount)
	require.Len(t, orgOverview.Series, 30)
	require.Equal(t, org.BalanceMicros, orgOverview.BalanceMicros)
	require.Len(t, orgOverview.TopMembers, 1)
	require.Len(t, orgOverview.TopMembersByAmount, 1)
	require.Len(t, orgOverview.TopMembersByTokens, 1)
	require.Len(t, orgOverview.TopMembersByCalls, 1)
	require.Equal(t, alice.ID, orgOverview.TopMembersByCalls[0].UserID)
	require.Equal(t, alice.Username, orgOverview.TopMembersByCalls[0].Username)
	require.Equal(t, int64(1), orgOverview.TopMembers[0].Calls)
	require.Equal(t, int64(30), orgOverview.TopMembers[0].Tokens)
	require.Equal(t, int64(2000), orgOverview.TopMembers[0].ChargedMicros)

	memberOverview, err := e.llm.OrgOverview(bob.ID, org.ID, "7d")
	require.NoError(t, err)
	require.Zero(t, memberOverview.Calls)
	require.Zero(t, memberOverview.BalanceMicros)
	require.Empty(t, memberOverview.TopMembers)

	// The usage overview ranks active members by charged amount. A manager
	// sees every member and a member only their own row.
	usageOverview, err := e.llm.OrgUsageOverview(alice.ID, org.ID, "30d")
	require.NoError(t, err)
	require.Equal(t, "30d", usageOverview.Window)
	require.Equal(t, int64(1), usageOverview.Calls)
	require.Equal(t, int64(2000), usageOverview.ChargedMicros)
	require.Len(t, usageOverview.Series, 30)
	require.Len(t, usageOverview.Members, 2)
	require.Equal(t, alice.ID, usageOverview.Members[0].UserID)
	require.Equal(t, int64(1), usageOverview.Members[0].Calls)
	require.Equal(t, int64(2000), usageOverview.Members[0].ChargedMicros)
	require.Zero(t, usageOverview.Members[1].Calls)
	require.Nil(t, usageOverview.CycleStart)
	require.Nil(t, usageOverview.CycleEnd)

	memberUsageOverview, err := e.llm.OrgUsageOverview(bob.ID, org.ID, "7d")
	require.NoError(t, err)
	require.Len(t, memberUsageOverview.Members, 1)
	require.Equal(t, bob.ID, memberUsageOverview.Members[0].UserID)
	require.Zero(t, memberUsageOverview.Calls)
	require.Zero(t, memberUsageOverview.ChargedMicros)
	_, err = e.llm.OrgUsageOverview(outsider.ID, org.ID, "7d")
	requireCode(t, err, "not_org_member")
	_, err = e.llm.OrgUsageOverview(alice.ID, org.ID, "1d")
	requireCode(t, err, "invalid_window")

	// Administrators can inspect every call and filter by organization.
	allUsage, allTotal, err := e.llm.AdminUsage(e.platformAdmin, "", 0, 0, 1, 20)
	require.NoError(t, err)
	require.Equal(t, int64(4), allTotal)
	require.Len(t, allUsage, 4)
	var tenantCall *service.UsageView
	for i := range allUsage {
		if allUsage[i].OrganizationID == org.ID {
			tenantCall = &allUsage[i]
		}
	}
	require.NotNil(t, tenantCall)
	require.Equal(t, org.Name, tenantCall.OrganizationName)
	_, orgFilteredTotal, err := e.llm.AdminUsage(e.platformAdmin, "", org.ID, 0, 1, 20)
	require.NoError(t, err)
	require.Equal(t, int64(1), orgFilteredTotal)
	_, _, err = e.llm.AdminUsage(alice, "", 0, 0, 1, 20)
	requireCode(t, err, "forbidden")

	adminOverview, err := e.llm.AdminOverview(e.platformAdmin, "7d")
	require.NoError(t, err)
	require.Equal(t, int64(4), adminOverview.Calls)
	require.Equal(t, int64(5000), adminOverview.CostMicros)
	require.Equal(t, int64(5), adminOverview.UserCount)
	require.Equal(t, int64(1), adminOverview.OrgCount)
	require.Equal(t, int64(1), adminOverview.ChannelCount)
	require.Equal(t, int64(1), adminOverview.ModelCount)
	require.Len(t, adminOverview.TopModels, 1)
	require.Len(t, adminOverview.TopChannels, 1)
	require.Equal(t, int64(1), adminOverview.TopChannels[0].Calls)
	require.Equal(t, int64(1), adminOverview.TopChannels[0].SuccessCalls)
	require.Len(t, adminOverview.TopOrganizations, 1)
	require.Equal(t, org.Name, adminOverview.TopOrganizations[0].OrganizationName)
	require.Len(t, adminOverview.TopUsers, 1)
	// User rankings count personal calls only, never organization calls.
	require.Equal(t, int64(3), adminOverview.TopUsers[0].Calls)
	require.Equal(t, alice.ID, adminOverview.TopUsers[0].UserID)
	require.Equal(t, alice.Username, adminOverview.TopUsers[0].Username)

	today := now.Format("2006-01-02")
	rangeStart := now.AddDate(0, 0, -6).Format("2006-01-02")
	rangeOverview, err := e.llm.AdminOverviewRange(e.platformAdmin, rangeStart, today, "")
	require.NoError(t, err)
	require.Equal(t, "day", rangeOverview.Granularity)
	require.Len(t, rangeOverview.Series, 7)
	require.Equal(t, int64(1), rangeOverview.OrgCount)
	require.Equal(t, int64(5), rangeOverview.UserCount)
	require.Equal(t, int64(1), rangeOverview.ChannelCount)
	require.Equal(t, int64(1), rangeOverview.ModelCount)
	require.Equal(t, rangeStart, rangeOverview.RangeStart)
	require.Equal(t, today, rangeOverview.RangeEnd)
	require.Equal(t, int64(4), rangeOverview.Calls)
	require.Equal(t, int64(1), rangeOverview.ActiveOrgCount)
	require.Equal(t, int64(1), rangeOverview.ActiveUserCount)
	require.Equal(t, int64(1), rangeOverview.ActiveChannelCount)
	require.Equal(t, int64(1), rangeOverview.ActiveModelCount)
	require.NotNil(t, rangeOverview.Previous)
	require.Zero(t, rangeOverview.Previous.Calls)
	require.NotNil(t, rangeOverview.ChannelHealth)
	require.Len(t, rangeOverview.TopModels, 1)
	require.Len(t, rangeOverview.TopOrganizationsByAmount, 1)
	require.Len(t, rangeOverview.TopOrganizationsByTokens, 1)
	require.Len(t, rangeOverview.TopOrganizationsByCalls, 1)
	require.Len(t, rangeOverview.TopUsersByAmount, 1)
	require.Len(t, rangeOverview.TopUsersByTokens, 1)
	require.Len(t, rangeOverview.TopUsersByCalls, 1)
	require.Equal(t, alice.ID, rangeOverview.TopUsersByCalls[0].UserID)
	require.Equal(t, int64(3), rangeOverview.TopUsersByCalls[0].Calls)
	_, err = e.llm.AdminOverviewRange(e.platformAdmin, today, "2000-01-01", "")
	requireCode(t, err, "invalid_range")
	_, err = e.llm.AdminOverviewRange(e.platformAdmin, "bad", today, "")
	requireCode(t, err, "invalid_range")

	// Default granularity follows the range length, and an explicit one wins.
	dayOverview, err := e.llm.AdminOverviewRange(e.platformAdmin, today, today, "auto")
	require.NoError(t, err)
	require.Equal(t, "hour", dayOverview.Granularity)
	require.Len(t, dayOverview.Series, 24)
	monthOverview, err := e.llm.AdminOverviewRange(e.platformAdmin, rangeStart, today, "month")
	require.NoError(t, err)
	require.Equal(t, "month", monthOverview.Granularity)
	require.NotEmpty(t, monthOverview.Series)
	hourOverview, err := e.llm.AdminOverviewRange(e.platformAdmin, rangeStart, today, "hour")
	require.NoError(t, err)
	require.Equal(t, "hour", hourOverview.Granularity)
	require.NotEmpty(t, hourOverview.Series)

	fromTime := now.Add(-2 * time.Hour).Format("2006-01-02T15:04")
	toTime := now.Format("2006-01-02T15:04")
	minuteOverview, err := e.llm.AdminOverviewRange(e.platformAdmin, fromTime, toTime, "")
	require.NoError(t, err)
	require.Equal(t, "minute", minuteOverview.Granularity)
	require.Greater(t, len(minuteOverview.Series), 60)
	require.Equal(t, fromTime, minuteOverview.RangeStart)
	require.Equal(t, toTime, minuteOverview.RangeEnd)

	_, err = e.llm.AdminOverviewRange(e.platformAdmin, rangeStart, today, "week")
	requireCode(t, err, "invalid_granularity")
	_, err = e.llm.AdminOverviewRange(e.platformAdmin, rangeStart, today, "minute")
	requireCode(t, err, "invalid_granularity")

	orgRange, err := e.llm.OrgOverviewRange(alice.ID, org.ID, rangeStart, today, "")
	require.NoError(t, err)
	require.Equal(t, "day", orgRange.Granularity)
	require.Len(t, orgRange.Series, 7)
	require.Equal(t, rangeStart, orgRange.RangeStart)
	require.Equal(t, today, orgRange.RangeEnd)
	require.Equal(t, int64(1), orgRange.Calls)
	require.Equal(t, int64(2000), orgRange.CostMicros)
	require.Equal(t, int64(2), orgRange.MemberCount)
	require.Equal(t, int64(0), orgRange.UnitCount)
	require.Equal(t, org.BalanceMicros, orgRange.BalanceMicros)
	require.Len(t, orgRange.TopMembers, 1)
	require.Len(t, orgRange.TopMembersByAmount, 1)
	require.Len(t, orgRange.TopMembersByTokens, 1)
	require.Len(t, orgRange.TopMembersByCalls, 1)
	require.Equal(t, alice.ID, orgRange.TopMembersByCalls[0].UserID)
	require.Equal(t, int64(1), orgRange.TopMembersByCalls[0].Calls)
	require.Equal(t, int64(30), orgRange.TopMembersByTokens[0].Tokens)
	require.Equal(t, int64(2000), orgRange.TopMembersByAmount[0].ChargedMicros)

	orgMinuteRange, err := e.llm.OrgOverviewRange(alice.ID, org.ID, fromTime, toTime, "")
	require.NoError(t, err)
	require.Equal(t, "minute", orgMinuteRange.Granularity)
	require.Greater(t, len(orgMinuteRange.Series), 60)
	require.Equal(t, fromTime, orgMinuteRange.RangeStart)
	require.Equal(t, toTime, orgMinuteRange.RangeEnd)

	orgHoursRange, err := e.llm.OrgOverviewRange(alice.ID, org.ID, rangeStart, today, "hour")
	require.NoError(t, err)
	require.Equal(t, "hour", orgHoursRange.Granularity)
	require.NotEmpty(t, orgHoursRange.Series)

	bobRange, err := e.llm.OrgOverviewRange(bob.ID, org.ID, today, today, "auto")
	require.NoError(t, err)
	require.Zero(t, bobRange.Calls)
	require.Zero(t, bobRange.BalanceMicros)
	require.Empty(t, bobRange.TopMembers)

	_, err = e.llm.OrgOverviewRange(alice.ID, org.ID, rangeStart, today, "week")
	requireCode(t, err, "invalid_granularity")
	_, err = e.llm.OrgOverviewRange(alice.ID, org.ID, rangeStart, today, "minute")
	requireCode(t, err, "invalid_granularity")
	_, err = e.llm.OrgOverviewRange(alice.ID, org.ID, today, "2000-01-01", "")
	requireCode(t, err, "invalid_range")
	_, err = e.llm.OrgOverviewRange(outsider.ID, org.ID, today, today, "")
	requireCode(t, err, "not_org_member")

	// A cleared range (both endpoints empty) covers all records in scope.
	personalRange, err := e.llm.PersonalOverviewRange(alice, rangeStart, today, "")
	require.NoError(t, err)
	require.Equal(t, "day", personalRange.Granularity)
	require.Len(t, personalRange.Series, 7)
	require.Equal(t, rangeStart, personalRange.RangeStart)
	require.Equal(t, today, personalRange.RangeEnd)
	require.Equal(t, int64(3), personalRange.Calls)
	require.Equal(t, int64(3000), personalRange.ChargedMicros)
	require.Equal(t, int64(3000), personalRange.CostMicros)
	require.Len(t, personalRange.TopModels, 1)
	require.Equal(t, alice.BalanceMicros, personalRange.BalanceMicros)

	personalMinuteRange, err := e.llm.PersonalOverviewRange(alice, fromTime, toTime, "")
	require.NoError(t, err)
	require.Equal(t, "minute", personalMinuteRange.Granularity)
	require.Greater(t, len(personalMinuteRange.Series), 60)
	require.Equal(t, fromTime, personalMinuteRange.RangeStart)
	require.Equal(t, toTime, personalMinuteRange.RangeEnd)

	personalAllTime, err := e.llm.PersonalOverviewRange(alice, "", "", "")
	require.NoError(t, err)
	require.Equal(t, "minute", personalAllTime.Granularity)
	require.Greater(t, len(personalAllTime.Series), 60)
	require.Equal(t, int64(3), personalAllTime.Calls)
	require.Equal(t, int64(3000), personalAllTime.ChargedMicros)
	require.NotEmpty(t, personalAllTime.RangeStart)
	require.NotEmpty(t, personalAllTime.RangeEnd)

	memberRange, err := e.llm.OrgMemberOverviewRange(alice.ID, org.ID, rangeStart, today, "")
	require.NoError(t, err)
	require.Equal(t, "day", memberRange.Granularity)
	require.Len(t, memberRange.Series, 7)
	require.Equal(t, int64(1), memberRange.Calls)
	require.Equal(t, int64(2000), memberRange.ChargedMicros)
	require.Equal(t, int64(30), memberRange.PromptTokens+memberRange.CompletionTokens)
	require.Len(t, memberRange.TopModels, 1)

	memberAllTime, err := e.llm.OrgMemberOverviewRange(alice.ID, org.ID, "", "", "")
	require.NoError(t, err)
	require.Equal(t, int64(1), memberAllTime.Calls)
	require.Equal(t, int64(2000), memberAllTime.ChargedMicros)
	require.Equal(t, "minute", memberAllTime.Granularity)
	require.NotEmpty(t, memberAllTime.RangeStart)
	require.NotEmpty(t, memberAllTime.RangeEnd)

	bobMemberRange, err := e.llm.OrgMemberOverviewRange(bob.ID, org.ID, rangeStart, today, "")
	require.NoError(t, err)
	require.Zero(t, bobMemberRange.Calls)
	require.Empty(t, bobMemberRange.TopModels)
	bobMemberAllTime, err := e.llm.OrgMemberOverviewRange(bob.ID, org.ID, "", "", "")
	require.NoError(t, err)
	require.Zero(t, bobMemberAllTime.Calls)
	require.NotEmpty(t, bobMemberAllTime.Series)

	_, err = e.llm.PersonalOverviewRange(alice, rangeStart, today, "week")
	requireCode(t, err, "invalid_granularity")
	_, err = e.llm.PersonalOverviewRange(alice, rangeStart, today, "minute")
	requireCode(t, err, "invalid_granularity")
	_, err = e.llm.PersonalOverviewRange(alice, rangeStart, "", "")
	requireCode(t, err, "invalid_range")
	_, err = e.llm.OrgMemberOverviewRange(alice.ID, org.ID, rangeStart, today, "week")
	requireCode(t, err, "invalid_granularity")
	_, err = e.llm.OrgMemberOverviewRange(alice.ID, org.ID, rangeStart, "", "")
	requireCode(t, err, "invalid_range")
	_, err = e.llm.OrgMemberOverviewRange(outsider.ID, org.ID, today, today, "")
	requireCode(t, err, "not_org_member")
	_, err = e.llm.PersonalOverviewRange(e.platformAdmin, today, today, "")
	requireCode(t, err, "admin_personal_forbidden")

	adminAllTime, err := e.llm.AdminOverviewRange(e.platformAdmin, "", "", "")
	require.NoError(t, err)
	require.Equal(t, "minute", adminAllTime.Granularity)
	require.Greater(t, len(adminAllTime.Series), 60)
	require.Equal(t, int64(4), adminAllTime.Calls)
	require.Equal(t, int64(5000), adminAllTime.CostMicros)
	require.Equal(t, int64(1), adminAllTime.OrgCount)
	require.Equal(t, int64(5), adminAllTime.UserCount)
	require.Equal(t, int64(1), adminAllTime.ChannelCount)
	require.Equal(t, int64(1), adminAllTime.ModelCount)
	require.NotEmpty(t, adminAllTime.RangeStart)
	require.NotEmpty(t, adminAllTime.RangeEnd)
	require.Len(t, adminAllTime.TopUsersByCalls, 1)
	require.Equal(t, alice.ID, adminAllTime.TopUsersByCalls[0].UserID)

	orgAllTime, err := e.llm.OrgOverviewRange(alice.ID, org.ID, "", "", "")
	require.NoError(t, err)
	require.Equal(t, int64(1), orgAllTime.Calls)
	require.Equal(t, int64(2000), orgAllTime.CostMicros)
	require.Equal(t, int64(2), orgAllTime.MemberCount)
	require.Equal(t, org.BalanceMicros, orgAllTime.BalanceMicros)
	require.Len(t, orgAllTime.TopMembersByCalls, 1)
	require.Equal(t, alice.ID, orgAllTime.TopMembersByCalls[0].UserID)
	require.NotEmpty(t, orgAllTime.RangeStart)
	require.NotEmpty(t, orgAllTime.RangeEnd)

	_, err = e.llm.AdminOverviewRange(e.platformAdmin, today, "", "")
	requireCode(t, err, "invalid_range")
	_, err = e.llm.AdminOverviewRange(e.platformAdmin, "", "", "week")
	requireCode(t, err, "invalid_granularity")
	_, err = e.llm.OrgOverviewRange(alice.ID, org.ID, "", "", "week")
	requireCode(t, err, "invalid_granularity")
}

// Alert rules notify once when a watched balance crosses below its threshold,
// re-arm after the balance recovers, and never pile up while it stays low.
func TestAlertRulesAndCallStatuses(t *testing.T) {
	e := setupEnv(t)
	user := e.register(t, "alertuser")
	owner := e.register(t, "alertowner")
	admin := e.register(t, "alertadmin")
	member := e.register(t, "alertmember")

	alerts := service.NewAlertService(e.db)

	rule, err := alerts.SaveRule(user, service.AlertRuleInput{
		Metric: model.AlertMetricBalance, ThresholdMicros: 5 * service.MicrosPerCNY,
	})
	require.NoError(t, err)
	require.True(t, rule.Enabled)

	unread, err := alerts.UnreadCount(user.ID)
	require.NoError(t, err)
	require.Equal(t, int64(1), unread, "a threshold above the current balance alerts immediately")
	list, total, err := alerts.ListAlerts(user.ID, 1, 20)
	require.NoError(t, err)
	require.Equal(t, int64(1), total)
	require.Equal(t, model.AlertMetricBalance, list[0].Metric)
	require.Zero(t, list[0].ValueMicros)
	require.False(t, list[0].Read)

	updated, err := alerts.MarkAllRead(user.ID)
	require.NoError(t, err)
	require.Equal(t, int64(1), updated)
	unread, err = alerts.UnreadCount(user.ID)
	require.NoError(t, err)
	require.Zero(t, unread)

	// The rule stays armed off while the balance remains low.
	alerts.EvaluateUser(user.ID)
	unread, err = alerts.UnreadCount(user.ID)
	require.NoError(t, err)
	require.Zero(t, unread)

	// A top-up above the threshold re-arms the rule, and the next drop alerts
	// again.
	balance, err := e.llm.AdjustUserBalance(e.platformAdmin, user.ID, 10*service.MicrosPerCNY, "top-up", testMeta)
	require.NoError(t, err)
	require.Equal(t, 10*service.MicrosPerCNY, balance)
	unread, err = alerts.UnreadCount(user.ID)
	require.NoError(t, err)
	require.Zero(t, unread)
	balance, err = e.llm.AdjustUserBalance(e.platformAdmin, user.ID, -9*service.MicrosPerCNY, "correction", testMeta)
	require.NoError(t, err)
	require.Equal(t, service.MicrosPerCNY, balance)
	unread, err = alerts.UnreadCount(user.ID)
	require.NoError(t, err)
	require.Equal(t, int64(1), unread)
	balance, err = e.llm.AdjustUserBalance(e.platformAdmin, user.ID, -service.MicrosPerCNY, "correction", testMeta)
	require.NoError(t, err)
	require.Zero(t, balance, "a wallet is never charged below zero")
	unread, err = alerts.UnreadCount(user.ID)
	require.NoError(t, err)
	require.Equal(t, int64(1), unread, "staying below the threshold does not create duplicates")

	// A recipient can mark one notification read and delete it; other users
	// cannot touch it, and repeated reads are harmless.
	list, total, err = alerts.ListAlerts(user.ID, 1, 20)
	require.NoError(t, err)
	require.Equal(t, int64(2), total, "the read alert and the new alert are both kept")
	alertID := list[0].ID
	requireCode(t, alerts.MarkRead(owner.ID, alertID), "not_found")
	require.NoError(t, alerts.MarkRead(user.ID, alertID))
	require.NoError(t, alerts.MarkRead(user.ID, alertID))
	unread, err = alerts.UnreadCount(user.ID)
	require.NoError(t, err)
	require.Zero(t, unread)
	requireCode(t, alerts.DeleteAlert(owner.ID, alertID), "not_found")
	require.NoError(t, alerts.DeleteAlert(user.ID, alertID))
	_, total, err = alerts.ListAlerts(user.ID, 1, 20)
	require.NoError(t, err)
	require.Equal(t, int64(1), total, "deleting one notification keeps the rest")
	requireCode(t, alerts.DeleteAlert(user.ID, alertID), "not_found")

	org, err := e.admin.CreateOrganization(e.platformAdmin, "Alert Org", "", owner.ID, testMeta)
	require.NoError(t, err)
	require.NoError(t, e.admin.AddMember(e.platformAdmin, org.ID, admin.ID, model.OrgRoleAdmin, nil, testMeta))
	require.NoError(t, e.admin.AddMember(e.platformAdmin, org.ID, member.ID, model.OrgRoleMember, nil, testMeta))

	// Organization balance rules notify every owner and admin.
	_, err = alerts.SaveRule(owner, service.AlertRuleInput{
		Metric: model.AlertMetricOrgBalance, OrganizationID: org.ID, ThresholdMicros: 5 * service.MicrosPerCNY,
	})
	require.NoError(t, err)
	ownerUnread, err := alerts.UnreadCount(owner.ID)
	require.NoError(t, err)
	require.Equal(t, int64(1), ownerUnread)
	adminUnread, err := alerts.UnreadCount(admin.ID)
	require.NoError(t, err)
	require.Equal(t, int64(1), adminUnread)

	rules, err := alerts.ListRules(admin)
	require.NoError(t, err)
	require.Len(t, rules, 1, "a second admin sees the organization rule")
	require.Equal(t, org.ID, rules[0].OrganizationID)
	require.Equal(t, org.Name, rules[0].OrganizationName)

	_, err = alerts.SaveRule(member, service.AlertRuleInput{
		Metric: model.AlertMetricOrgBalance, OrganizationID: org.ID, ThresholdMicros: service.MicrosPerCNY,
	})
	requireCode(t, err, "forbidden")

	_, err = e.llm.AdjustOrgBalance(e.platformAdmin, org.ID, 10*service.MicrosPerCNY, "top-up", testMeta)
	require.NoError(t, err)

	// A member allowance rule applies only while the allowance exists.
	_, err = e.llm.SetMemberQuota(owner, org.ID, member.ID, service.MemberQuotaInput{QuotaMicros: 10 * service.MicrosPerCNY}, testMeta)
	require.NoError(t, err)
	_, err = alerts.SaveRule(member, service.AlertRuleInput{
		Metric: model.AlertMetricMemberQuota, OrganizationID: org.ID, ThresholdMicros: 2 * service.MicrosPerCNY,
	})
	require.NoError(t, err)
	memberUnread, err := alerts.UnreadCount(member.ID)
	require.NoError(t, err)
	require.Zero(t, memberUnread, "an allowance above the threshold does not alert")

	_, err = e.llm.SetMemberQuota(owner, org.ID, member.ID, service.MemberQuotaInput{QuotaMicros: service.MicrosPerCNY}, testMeta)
	require.NoError(t, err)
	memberUnread, err = alerts.UnreadCount(member.ID)
	require.NoError(t, err)
	require.Equal(t, int64(1), memberUnread, "a lowered allowance alerts the member")

	// Failure and success rows record the caller and provider status codes.
	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":{"message":"boom"}}`, http.StatusInternalServerError)
	}))
	defer failing.Close()
	channel, err := e.llm.CreateChannel(e.platformAdmin, service.ChannelInput{
		Name: "Alert failing", Provider: "openai", BaseURL: failing.URL, APIKey: "sk-alert", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	statusModel, err := e.llm.CreateModel(e.platformAdmin, service.ModelInput{
		Name: "alert-status-model", DisplayName: "Alert Status Model",
		InputPrice: 1, OutputPrice: 1, Currency: "CNY", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	linkModels(t, e, channel, statusModel.ID)

	token := &model.APIToken{ID: 4200, UserID: e.platformAdmin.ID, Status: model.TokenStatusActive}
	item, selectedChannel, err := e.llm.ResolveTokenModel(token, "alert-status-model")
	require.NoError(t, err)
	_, chatErr := e.llm.Chat(context.Background(), selectedChannel, item, []service.ChatMessage{{Role: "user", Content: "hi"}}, 16, service.ChatOptions{})
	require.Error(t, chatErr)
	var upstreamErr *service.Error
	require.ErrorAs(t, chatErr, &upstreamErr)
	require.Equal(t, 502, upstreamErr.Status)
	require.Equal(t, 500, upstreamErr.UpstreamStatus, "the raw provider status is captured")

	require.NoError(t, e.llm.RecordFailedCall(token, nil, item, service.CallTrace{
		ChannelID: selectedChannel.ID, HTTPStatus: 502, UpstreamStatus: 500,
	}, "upstream_error"))
	var failed model.UsageLog
	require.NoError(t, e.db.Where("token_id = ? AND status = ?", token.ID, service.CallStatusError).Last(&failed).Error)
	require.Equal(t, 502, failed.HTTPStatus)
	require.Equal(t, 500, failed.UpstreamStatus)

	require.NoError(t, e.llm.SettleCharge(token, &service.ChargePlan{Source: service.BillingSourceFree}, item,
		service.ChatUsage{PromptTokens: 3}, service.CallTrace{HTTPStatus: 200, UpstreamStatus: 200}))
	var succeeded model.UsageLog
	require.NoError(t, e.db.Where("token_id = ? AND status = ?", token.ID, service.CallStatusSuccess).Last(&succeeded).Error)
	require.Equal(t, 200, succeeded.HTTPStatus)
	require.Equal(t, 200, succeeded.UpstreamStatus)
}

// TestImageGenerationRelayOpenAICompatible relays an image request through the
// generic OpenAI-compatible adaptor: the endpoint, credentials and model are
// rewritten while provider-specific fields pass through untouched, and the
// returned image count is what settlement bills.
func TestImageGenerationRelayOpenAICompatible(t *testing.T) {
	e := setupEnv(t)

	var gotPath, gotAuth string
	var gotBody map[string]json.RawMessage
	upstreamBody := `{"created":123,"data":[{"url":"https://cdn.example.com/a.png"},{"url":"https://cdn.example.com/b.png"}]}`
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, upstreamBody)
	}))
	defer upstream.Close()

	channel, err := e.llm.CreateChannel(e.platformAdmin, service.ChannelInput{
		Name: "image-upstream", DisplayName: "Image upstream", Provider: "openai",
		BaseURL: upstream.URL + "/v1", APIKey: "sk-image", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	imageModel, err := e.llm.CreateModel(e.platformAdmin, service.ModelInput{
		Name: "image-test", DisplayName: "Image Test", Type: model.ModelTypeImage,
		UnitPrice: 0.5, Currency: "CNY", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	linkModels(t, e, channel, imageModel.ID)

	var stored model.Model
	require.NoError(t, e.db.First(&stored, imageModel.ID).Error)

	raw := []byte(`{"model":"image-test","prompt":"a cat","n":2,"seed":42,"response_format":"b64_json"}`)
	request := &dto.ImageRequest{Model: "image-test", Prompt: "a cat"}
	result, usedChannel, attempts, err := e.llm.ImageRoute(context.Background(), &stored, request, raw, 2)
	require.NoError(t, err)
	require.Equal(t, channel.ID, usedChannel.ID)
	require.Equal(t, 1, attempts)
	require.Equal(t, "/v1/images/generations", gotPath)
	require.Equal(t, "Bearer sk-image", gotAuth)
	require.JSONEq(t, `"image-test"`, string(gotBody["model"]))
	require.JSONEq(t, `42`, string(gotBody["seed"]), "unknown provider fields are forwarded")
	require.Equal(t, 2, result.Usage.ImageCount)
	require.Len(t, result.Images, 2)
	require.JSONEq(t, upstreamBody, string(result.Body))
	require.Equal(t, int64(1_000_000), e.llm.CostMicros(&stored, result.Usage), "two images at 0.5 CNY each")
}

// TestImageGenerationRelayGeminiImagen relays through the private Gemini
// adaptor: the request becomes an Imagen predict call and the predictions are
// converted back to the OpenAI image shape.
func TestImageGenerationRelayGeminiImagen(t *testing.T) {
	e := setupEnv(t)

	var gotPath, gotKey string
	var gotBody dto.GeminiImageRequest
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotKey = r.Header.Get("x-goog-api-key")
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"predictions":[{"bytesBase64Encoded":"AAAA"},{"bytesBase64Encoded":"BBBB"}]}`)
	}))
	defer upstream.Close()

	channel, err := e.llm.CreateChannel(e.platformAdmin, service.ChannelInput{
		Name: "imagen-upstream", DisplayName: "Imagen upstream", Provider: "gemini", Protocol: "gemini",
		BaseURL: upstream.URL, APIKey: "google-key", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	imageModel, err := e.llm.CreateModel(e.platformAdmin, service.ModelInput{
		Name: "imagen-3.0-generate-002", DisplayName: "Imagen", Type: model.ModelTypeImage,
		UnitPrice: 1, Currency: "CNY", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	linkModels(t, e, channel, imageModel.ID)

	var stored model.Model
	require.NoError(t, e.db.First(&stored, imageModel.ID).Error)

	raw := []byte(`{"model":"imagen-3.0-generate-002","prompt":"a cat","n":2,"size":"1792x1024","quality":"hd"}`)
	request := &dto.ImageRequest{Model: "imagen-3.0-generate-002", Prompt: "a cat"}
	result, usedChannel, attempts, err := e.llm.ImageRoute(context.Background(), &stored, request, raw, 2)
	require.NoError(t, err)
	require.Equal(t, channel.ID, usedChannel.ID)
	require.Equal(t, 1, attempts)
	require.Equal(t, "/v1beta/models/imagen-3.0-generate-002:predict", gotPath)
	require.Equal(t, "google-key", gotKey)
	require.Equal(t, "a cat", gotBody.Instances[0].Prompt)
	require.Equal(t, 2, gotBody.Parameters.SampleCount)
	require.Equal(t, "16:9", gotBody.Parameters.AspectRatio)
	require.Equal(t, "2K", gotBody.Parameters.ImageSize)
	require.Equal(t, 2, result.Usage.ImageCount)
	require.Len(t, result.Images, 2)
	require.Equal(t, "AAAA", result.Images[0].B64Json)

	var openAI dto.ImageResponse
	require.NoError(t, json.Unmarshal(result.Body, &openAI))
	require.Len(t, openAI.Data, 2)
}

func TestMonitoringIntervalSettings(t *testing.T) {
	e := setupEnv(t)
	require.Equal(t, 1, e.settings.ChannelMonitorIntervalMinutes())
	require.Equal(t, 5, e.settings.SystemMonitorIntervalMinutes())

	view, err := e.settings.Update(e.platformAdmin, service.SettingsInput{
		DefaultMaxOrgs:                3,
		TrialDailyLimit:               100,
		TrialRPM:                      30,
		ChannelMonitorIntervalMinutes: 10,
		SystemMonitorIntervalMinutes:  30,
	}, testMeta)
	require.NoError(t, err)
	require.Equal(t, 10, view.ChannelMonitorIntervalMinutes)
	require.Equal(t, 30, view.SystemMonitorIntervalMinutes)
	require.Equal(t, 10*time.Minute, e.settings.ChannelMonitorInterval())
	require.Equal(t, 30*time.Minute, e.settings.SystemMonitorInterval())

	reloaded := service.NewSettingsService(e.db, e.audit, 3, 100, 30, false, 24*time.Hour, 7*24*time.Hour, time.Minute)
	require.Equal(t, 10, reloaded.ChannelMonitorIntervalMinutes())
	require.Equal(t, 30, reloaded.SystemMonitorIntervalMinutes())

	_, err = e.settings.Update(e.platformAdmin, service.SettingsInput{
		DefaultMaxOrgs:                3,
		TrialDailyLimit:               100,
		TrialRPM:                      30,
		ChannelMonitorIntervalMinutes: 1441,
		SystemMonitorIntervalMinutes:  5,
	}, testMeta)
	requireCode(t, err, "invalid_channel_monitor_interval")
}

func TestSystemMonitorCollectsAndServesResources(t *testing.T) {
	e := setupEnv(t)
	monitor := service.NewSystemMonitorService(e.db, e.settings, "/", nil)
	require.NoError(t, monitor.Sample(context.Background()))

	view, err := monitor.SystemResources("1h")
	require.NoError(t, err)
	require.Equal(t, "1h", view.Window)
	require.Equal(t, 5, view.IntervalMinutes)
	require.NotNil(t, view.Latest)
	require.Len(t, view.History, 1)
	require.Greater(t, view.Latest.Disk.TotalBytes, int64(0))
	require.GreaterOrEqual(t, view.Latest.Disk.UsedPercent, float64(0))
	require.LessOrEqual(t, view.Latest.Disk.UsedPercent, float64(100))
	require.NotEmpty(t, view.Latest.Database.Name)
	require.Greater(t, view.Latest.Database.SizeBytes, int64(0))
	require.GreaterOrEqual(t, view.Latest.Memory.TotalBytes, int64(0))
	require.GreaterOrEqual(t, view.Latest.Network.ReceivedBytes, int64(0))

	_, err = monitor.SystemResources("90d")
	requireCode(t, err, "invalid_monitor_window")
}

func TestSystemAlertThresholdsAndEvaluation(t *testing.T) {
	e := setupEnv(t)
	view := e.settings.View()
	require.Equal(t, 80, view.AlertChannelSuccessRatePercent)
	require.Equal(t, 10000, view.AlertChannelLatencyMS)
	require.Equal(t, 90, view.AlertDiskUsagePercent)
	require.Equal(t, 90, view.AlertMemoryUsagePercent)

	// Omitted thresholds keep their values; explicit values and explicit zeros
	// are applied.
	diskLow, memoryOff := 1, 0
	_, err := e.settings.Update(e.platformAdmin, service.SettingsInput{
		DefaultMaxOrgs:          3,
		TrialDailyLimit:         100,
		TrialRPM:                30,
		AlertDiskUsagePercent:   &diskLow,
		AlertMemoryUsagePercent: &memoryOff,
	}, testMeta)
	require.NoError(t, err)
	view = e.settings.View()
	require.Equal(t, 1, view.AlertDiskUsagePercent)
	require.Equal(t, 0, view.AlertMemoryUsagePercent)
	require.Equal(t, 80, view.AlertChannelSuccessRatePercent)
	require.Equal(t, 10000, view.AlertChannelLatencyMS)

	diskInvalid := 101
	_, err = e.settings.Update(e.platformAdmin, service.SettingsInput{
		DefaultMaxOrgs:        3,
		TrialDailyLimit:       100,
		TrialRPM:              30,
		AlertDiskUsagePercent: &diskInvalid,
	}, testMeta)
	requireCode(t, err, "invalid_disk_alert_threshold")

	// A sample above the disk threshold creates one alert; a second sample does
	// not duplicate it.
	alerts := service.NewSystemAlertService(e.db, e.settings)
	monitor := service.NewSystemMonitorService(e.db, e.settings, "/", alerts)
	require.NoError(t, monitor.Sample(context.Background()))
	entries, total, err := alerts.List(1, 20, "active", "")
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	require.Equal(t, "disk_usage", entries[0].Metric)
	require.False(t, entries[0].Resolved)
	require.InDelta(t, 1, entries[0].ThresholdValue, 0.001)
	require.NoError(t, monitor.Sample(context.Background()))
	_, total, err = alerts.List(1, 20, "active", "")
	require.NoError(t, err)
	require.EqualValues(t, 1, total)

	// Disabling the disk threshold resolves the open alert.
	diskOff := 0
	_, err = e.settings.Update(e.platformAdmin, service.SettingsInput{
		DefaultMaxOrgs:        3,
		TrialDailyLimit:       100,
		TrialRPM:              30,
		AlertDiskUsagePercent: &diskOff,
	}, testMeta)
	require.NoError(t, err)
	require.NoError(t, monitor.Sample(context.Background()))
	_, total, err = alerts.List(1, 20, "active", "")
	require.NoError(t, err)
	require.EqualValues(t, 0, total)

	// Channel probes below the success-rate threshold raise a channel alert
	// that carries the observed rate and threshold.
	probeBase := time.Now().UTC().Truncate(time.Minute)
	probes := []model.ModelProbe{
		{ModelID: 1, ChannelID: 42, MeasuredAt: probeBase, LatencyMS: 1000, Success: true},
		{ModelID: 1, ChannelID: 42, MeasuredAt: probeBase.Add(-time.Minute), LatencyMS: 1000},
		{ModelID: 1, ChannelID: 42, MeasuredAt: probeBase.Add(-2 * time.Minute), LatencyMS: 1000},
		{ModelID: 1, ChannelID: 42, MeasuredAt: probeBase.Add(-3 * time.Minute), LatencyMS: 1000},
	}
	require.NoError(t, e.db.Create(&probes).Error)
	alerts.EvaluateChannels()
	entries, total, err = alerts.List(1, 20, "active", "")
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	require.Equal(t, "channel_success_rate", entries[0].Metric)
	require.EqualValues(t, 42, entries[0].ChannelID)
	require.InDelta(t, 25, entries[0].Value, 0.001)
	require.InDelta(t, 80, entries[0].ThresholdValue, 0.001)

	// Disabling the success-rate check resolves the open channel alert.
	rateOff := 0
	_, err = e.settings.Update(e.platformAdmin, service.SettingsInput{
		DefaultMaxOrgs: 3, TrialDailyLimit: 100, TrialRPM: 30,
		AlertChannelSuccessRatePercent: &rateOff,
	}, testMeta)
	require.NoError(t, err)
	alerts.EvaluateChannels()
	_, total, err = alerts.List(1, 20, "active", "")
	require.NoError(t, err)
	require.EqualValues(t, 0, total)
	_, resolvedTotal, err := alerts.List(1, 20, "resolved", "")
	require.NoError(t, err)
	require.EqualValues(t, 2, resolvedTotal)
}

// CheckCall is the shared gate for every modality: account and organization
// status, wallet and allowance coverage, and the full traffic-control chain
// all apply before an upstream call.
func TestCallChecksCoverStatusesQuotaAndRateChain(t *testing.T) {
	e := setupEnv(t)
	owner := e.register(t, "checkowner")
	member := e.register(t, "checkmember")
	org, err := e.admin.CreateOrganization(e.platformAdmin, "Check Org", "", owner.ID, testMeta)
	require.NoError(t, err)
	require.NoError(t, e.admin.AddMember(e.platformAdmin, org.ID, member.ID, model.OrgRoleMember, nil, testMeta))

	channel, err := e.llm.CreateChannel(e.platformAdmin, service.ChannelInput{
		Name: "Check Platform", Provider: "openai", BaseURL: "https://upstream.example/v1",
		APIKey: "sk-check", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	textModel, err := e.llm.CreateModel(e.platformAdmin, service.ModelInput{
		Name: "check-model", DisplayName: "Check Model",
		InputPrice: 10, OutputPrice: 30, Currency: "CNY", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	linkModels(t, e, channel, textModel.ID)
	var item model.Model
	require.NoError(t, e.db.First(&item, textModel.ID).Error)

	imageModel, err := e.llm.CreateModel(e.platformAdmin, service.ModelInput{
		Name: "check-image-model", DisplayName: "Check Image Model", Type: model.ModelTypeImage,
		UnitPrice: 1, Currency: "CNY", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	var imageItem model.Model
	require.NoError(t, e.db.First(&imageItem, imageModel.ID).Error)

	// Personal keys: balance, token RPM/TPM and the global personal default all
	// apply.
	personal := e.register(t, "checkpersonal")
	created, err := e.llm.CreateUserToken(personal, service.TokenInput{Name: "personal key"}, testMeta)
	require.NoError(t, err)
	personalToken, err := e.llm.ResolveToken(created.Key)
	require.NoError(t, err)
	_, err = e.llm.CheckCall(personalToken, &item, service.MicrosPerCNY, 10)
	requireCode(t, err, "insufficient_quota")
	_, err = e.llm.AdjustUserBalance(e.platformAdmin, personal.ID, 10*service.MicrosPerCNY, "top up", testMeta)
	require.NoError(t, err)
	plan, err := e.llm.CheckCall(personalToken, &item, service.MicrosPerCNY, 10)
	require.NoError(t, err)
	require.Equal(t, service.BillingSourceUserBalance, plan.Source)

	rpmCreated, err := e.llm.CreateUserToken(personal, service.TokenInput{Name: "rpm key", RPM: 1}, testMeta)
	require.NoError(t, err)
	rpmToken, err := e.llm.ResolveToken(rpmCreated.Key)
	require.NoError(t, err)
	_, err = e.llm.CheckCall(rpmToken, &item, service.MicrosPerCNY, 1)
	require.NoError(t, err)
	_, err = e.llm.CheckCall(rpmToken, &item, service.MicrosPerCNY, 1)
	requireCode(t, err, "api_key_rate_limited")

	tpmCreated, err := e.llm.CreateUserToken(personal, service.TokenInput{Name: "tpm key", TPM: 100}, testMeta)
	require.NoError(t, err)
	tpmToken, err := e.llm.ResolveToken(tpmCreated.Key)
	require.NoError(t, err)
	_, err = e.llm.CheckCall(tpmToken, &item, service.MicrosPerCNY, 101)
	requireCode(t, err, "api_key_tpm_exceeded")

	defaultUser := e.register(t, "checkdefaulttpm")
	defaultCreated, err := e.llm.CreateUserToken(defaultUser, service.TokenInput{Name: "default tpm key"}, testMeta)
	require.NoError(t, err)
	defaultToken, err := e.llm.ResolveToken(defaultCreated.Key)
	require.NoError(t, err)
	_, err = e.llm.AdjustUserBalance(e.platformAdmin, defaultUser.ID, service.MicrosPerCNY, "top up", testMeta)
	require.NoError(t, err)
	_, err = e.llm.CheckCall(defaultToken, &item, service.MicrosPerCNY, 30001)
	requireCode(t, err, "user_tpm_exceeded")

	// An explicit personal user limit applies to every personal key of the
	// account, replacing the global personal default as the shared user layer.
	overrideUser := e.register(t, "checkuserlimit")
	_, err = e.llm.SetUserTraffic(e.platformAdmin, overrideUser.ID, 1, 100, testMeta)
	require.NoError(t, err)
	_, err = e.llm.CreateUserToken(overrideUser, service.TokenInput{Name: "user cap too fast", RPM: 2}, testMeta)
	requireCode(t, err, "token_limits_exceed_parent")
	overrideCreated, err := e.llm.CreateUserToken(overrideUser, service.TokenInput{Name: "account limited key"}, testMeta)
	require.NoError(t, err)
	require.Equal(t, 1, overrideCreated.Token.EffectiveRPM)
	require.Equal(t, 100, overrideCreated.Token.EffectiveTPM)
	overrideToken, err := e.llm.ResolveToken(overrideCreated.Key)
	require.NoError(t, err)
	_, err = e.llm.AdjustUserBalance(e.platformAdmin, overrideUser.ID, 10*service.MicrosPerCNY, "top up", testMeta)
	require.NoError(t, err)
	_, err = e.llm.CheckCall(overrideToken, &item, service.MicrosPerCNY, 50)
	require.NoError(t, err)
	_, err = e.llm.CheckCall(overrideToken, &item, service.MicrosPerCNY, 50)
	requireCode(t, err, "user_rate_limited")

	disabledUser := e.register(t, "checkdisabled")
	disabledCreated, err := e.llm.CreateUserToken(disabledUser, service.TokenInput{Name: "disabled key"}, testMeta)
	require.NoError(t, err)
	disabledToken, err := e.llm.ResolveToken(disabledCreated.Key)
	require.NoError(t, err)
	_, err = e.llm.AdjustUserBalance(e.platformAdmin, disabledUser.ID, service.MicrosPerCNY, "top up", testMeta)
	require.NoError(t, err)
	require.NoError(t, e.admin.SetUserStatus(e.platformAdmin, disabledUser.ID, model.UserStatusDisabled, testMeta))
	_, err = e.llm.CheckCall(disabledToken, &item, service.MicrosPerCNY, 10)
	requireCode(t, err, "user_disabled")
	_, err = e.llm.CheckCall(disabledToken, &imageItem, service.MicrosPerCNY, 0)
	requireCode(t, err, "user_disabled")

	// Organization keys: creator allowance, organization wallet, enabled
	// organization and enabled creator.
	orgCreated, err := e.llm.CreateToken(member, org.ID, service.TokenInput{
		Name: "org key",
	}, testMeta)
	require.NoError(t, err)
	orgToken, err := e.llm.ResolveToken(orgCreated.Key)
	require.NoError(t, err)
	_, err = e.llm.CheckCall(orgToken, &item, service.MicrosPerCNY, 10)
	requireCode(t, err, "member_quota_not_assigned")
	_, err = e.llm.AdjustOrgBalance(e.platformAdmin, org.ID, 10*service.MicrosPerCNY, "top up", testMeta)
	require.NoError(t, err)
	_, err = e.llm.SetMemberQuota(owner, org.ID, member.ID, service.MemberQuotaInput{QuotaMicros: 5 * service.MicrosPerCNY}, testMeta)
	require.NoError(t, err)
	plan, err = e.llm.CheckCall(orgToken, &item, service.MicrosPerCNY, 10)
	require.NoError(t, err)
	require.Equal(t, service.BillingSourceOrgBalance, plan.Source)
	require.NotNil(t, plan.Member)

	require.NoError(t, e.admin.SetOrganizationStatus(e.platformAdmin, org.ID, model.OrgStatusSuspended, testMeta))
	_, err = e.llm.CheckCall(orgToken, &item, service.MicrosPerCNY, 10)
	requireCode(t, err, "organization_unavailable")
	require.NoError(t, e.admin.SetOrganizationStatus(e.platformAdmin, org.ID, model.OrgStatusActive, testMeta))

	require.NoError(t, e.admin.SetUserStatus(e.platformAdmin, member.ID, model.UserStatusDisabled, testMeta))
	_, err = e.llm.CheckCall(orgToken, &item, service.MicrosPerCNY, 10)
	requireCode(t, err, "user_disabled")
	require.NoError(t, e.admin.SetUserStatus(e.platformAdmin, member.ID, model.UserStatusActive, testMeta))

	ownerCreated, err := e.llm.CreateToken(owner, org.ID, service.TokenInput{Name: "owner key"}, testMeta)
	require.NoError(t, err)
	ownerToken, err := e.llm.ResolveToken(ownerCreated.Key)
	require.NoError(t, err)
	require.NoError(t, e.admin.SetUserStatus(e.platformAdmin, owner.ID, model.UserStatusDisabled, testMeta))
	_, err = e.llm.CheckCall(ownerToken, &item, service.MicrosPerCNY, 10)
	requireCode(t, err, "user_disabled")
	require.NoError(t, e.admin.SetUserStatus(e.platformAdmin, owner.ID, model.UserStatusActive, testMeta))

	// Tenant RPM: every member and key in the organization shares the window.
	tenantOwner := e.register(t, "tenantowner")
	tenantMember := e.register(t, "tenantmember")
	tenantOrg, err := e.admin.CreateOrganization(e.platformAdmin, "Tenant Rate Org", "", tenantOwner.ID, testMeta)
	require.NoError(t, err)
	require.NoError(t, e.admin.AddMember(e.platformAdmin, tenantOrg.ID, tenantMember.ID, model.OrgRoleMember, nil, testMeta))
	_, err = e.llm.AdjustOrgBalance(e.platformAdmin, tenantOrg.ID, 10*service.MicrosPerCNY, "top up", testMeta)
	require.NoError(t, err)
	_, err = e.llm.SetMemberQuota(tenantOwner, tenantOrg.ID, tenantMember.ID, service.MemberQuotaInput{QuotaMicros: 5 * service.MicrosPerCNY}, testMeta)
	require.NoError(t, err)
	_, err = e.llm.SetTenantTraffic(e.platformAdmin, tenantOrg.ID, 2, 100000, testMeta)
	require.NoError(t, err)
	tenantCreated, err := e.llm.CreateToken(tenantMember, tenantOrg.ID, service.TokenInput{
		Name: "tenant key",
	}, testMeta)
	require.NoError(t, err)
	tenantToken, err := e.llm.ResolveToken(tenantCreated.Key)
	require.NoError(t, err)
	for range 2 {
		_, err = e.llm.CheckCall(tenantToken, &item, service.MicrosPerCNY, 10)
		require.NoError(t, err)
	}
	_, err = e.llm.CheckCall(tenantToken, &item, service.MicrosPerCNY, 10)
	requireCode(t, err, "organization_rate_limited")
	_, err = e.llm.SetTenantTraffic(e.platformAdmin, tenantOrg.ID, 100000, 100, testMeta)
	require.NoError(t, err)
	_, err = e.llm.CheckCall(tenantToken, &item, service.MicrosPerCNY, 81)
	requireCode(t, err, "organization_tpm_exceeded")

	// Member RPM/TPM and API key RPM/TPM apply inside one organization.
	memberOwner := e.register(t, "memberrateowner")
	memberOrg, err := e.admin.CreateOrganization(e.platformAdmin, "Member Rate Org", "", memberOwner.ID, testMeta)
	require.NoError(t, err)
	_, err = e.llm.AdjustOrgBalance(e.platformAdmin, memberOrg.ID, 10*service.MicrosPerCNY, "top up", testMeta)
	require.NoError(t, err)
	newMember := func(name string) *model.User {
		u := e.register(t, name)
		require.NoError(t, e.admin.AddMember(e.platformAdmin, memberOrg.ID, u.ID, model.OrgRoleMember, nil, testMeta))
		_, err := e.llm.SetMemberQuota(memberOwner, memberOrg.ID, u.ID, service.MemberQuotaInput{QuotaMicros: service.MicrosPerCNY}, testMeta)
		require.NoError(t, err)
		return u
	}
	memberRPMUser := newMember("memberrpmuser")
	_, err = e.llm.SetMemberTraffic(memberOwner, memberOrg.ID, memberRPMUser.ID, 1, 100000, testMeta)
	require.NoError(t, err)
	memberRPMCreated, err := e.llm.CreateToken(memberRPMUser, memberOrg.ID, service.TokenInput{
		Name: "member rpm key",
	}, testMeta)
	require.NoError(t, err)
	memberRPMToken, err := e.llm.ResolveToken(memberRPMCreated.Key)
	require.NoError(t, err)
	_, err = e.llm.CheckCall(memberRPMToken, &item, service.MicrosPerCNY, 10)
	require.NoError(t, err)
	_, err = e.llm.CheckCall(memberRPMToken, &item, service.MicrosPerCNY, 10)
	requireCode(t, err, "user_rate_limited")

	memberTPMUser := newMember("membertpmuser")
	_, err = e.llm.SetMemberTraffic(memberOwner, memberOrg.ID, memberTPMUser.ID, 0, 100, testMeta)
	require.NoError(t, err)
	memberTPMCreated, err := e.llm.CreateToken(memberTPMUser, memberOrg.ID, service.TokenInput{
		Name: "member tpm key",
	}, testMeta)
	require.NoError(t, err)
	memberTPMToken, err := e.llm.ResolveToken(memberTPMCreated.Key)
	require.NoError(t, err)
	_, err = e.llm.CheckCall(memberTPMToken, &item, service.MicrosPerCNY, 101)
	requireCode(t, err, "user_tpm_exceeded")

	// Traffic-control TPM reserves only the prompt estimate before the call
	// and records the measured completion tokens when settlement runs.
	settleTPMUser := newMember("settletpmuser")
	_, err = e.llm.SetMemberTraffic(memberOwner, memberOrg.ID, settleTPMUser.ID, 0, 100, testMeta)
	require.NoError(t, err)
	settleTPMCreated, err := e.llm.CreateToken(settleTPMUser, memberOrg.ID, service.TokenInput{
		Name: "settle tpm key",
	}, testMeta)
	require.NoError(t, err)
	settleTPMToken, err := e.llm.ResolveToken(settleTPMCreated.Key)
	require.NoError(t, err)
	settlePlan, err := e.llm.CheckCall(settleTPMToken, &item, 0, 10)
	require.NoError(t, err, "a small prompt is admitted even when the output ceiling exceeds TPM")
	require.NoError(t, e.llm.SettleCharge(settleTPMToken, settlePlan, &item, service.ChatUsage{
		PromptTokens: 10, CompletionTokens: 85, TotalTokens: 95,
	}, service.CallTrace{RequestID: "req_settle_tpm"}))
	_, err = e.llm.CheckCall(settleTPMToken, &item, 0, 6)
	requireCode(t, err, "user_tpm_exceeded")

	tokenLimitUser := newMember("tokenlimituser")
	tokenRPMLimitCreated, err := e.llm.CreateToken(tokenLimitUser, memberOrg.ID, service.TokenInput{
		Name: "token rpm key", RPM: 1,
	}, testMeta)
	require.NoError(t, err)
	tokenRPMLimit, err := e.llm.ResolveToken(tokenRPMLimitCreated.Key)
	require.NoError(t, err)
	_, err = e.llm.CheckCall(tokenRPMLimit, &item, service.MicrosPerCNY, 1)
	require.NoError(t, err)
	_, err = e.llm.CheckCall(tokenRPMLimit, &item, service.MicrosPerCNY, 1)
	requireCode(t, err, "api_key_rate_limited")

	tokenTPMLimitCreated, err := e.llm.CreateToken(tokenLimitUser, memberOrg.ID, service.TokenInput{
		Name: "token tpm key", TPM: 100,
	}, testMeta)
	require.NoError(t, err)
	tokenTPMLimit, err := e.llm.ResolveToken(tokenTPMLimitCreated.Key)
	require.NoError(t, err)
	_, err = e.llm.CheckCall(tokenTPMLimit, &item, service.MicrosPerCNY, 101)
	requireCode(t, err, "api_key_tpm_exceeded")
}

// Channel-model effective RPM/TPM limits come from the link override or the
// catalog model default. A limited channel is skipped so chat and image
// routing falls back to the next channel.
func TestChannelModelRateLimitsAndFallback(t *testing.T) {
	e := setupEnv(t)

	limitModel, err := e.llm.CreateModel(e.platformAdmin, service.ModelInput{
		Name: "limit-model", DisplayName: "Limit Model",
		InputPrice: 1, OutputPrice: 1, Currency: "CNY",
		ContextLength: 128000, MaxOutput: 4096, RPM: 600, TPM: 90000, Status: "active",
	}, testMeta)
	require.NoError(t, err)
	limitChannel, err := e.llm.CreateChannel(e.platformAdmin, service.ChannelInput{
		Name: "limit channel", Provider: "openai", BaseURL: "https://upstream.example/v1",
		APIKey: "sk-limit", Status: "active",
		ModelLinks: []service.ChannelModelInput{{ModelID: limitModel.ID, RPM: 1, TPM: 100}},
	}, testMeta)
	require.NoError(t, err)
	tpmChannel, err := e.llm.CreateChannel(e.platformAdmin, service.ChannelInput{
		Name: "tpm channel", Provider: "openai", BaseURL: "https://upstream.example/v1",
		APIKey: "sk-tpm", Status: "active",
		ModelLinks: []service.ChannelModelInput{{ModelID: limitModel.ID, TPM: 50}},
	}, testMeta)
	require.NoError(t, err)
	var storedLimit model.Model
	require.NoError(t, e.db.First(&storedLimit, limitModel.ID).Error)
	require.NoError(t, e.llm.AllowChannelModel(limitChannel.ID, &storedLimit, 10))
	err = e.llm.AllowChannelModel(limitChannel.ID, &storedLimit, 10)
	requireCode(t, err, "rate_limited")
	err = e.llm.AllowChannelModel(tpmChannel.ID, &storedLimit, 51)
	requireCode(t, err, "rate_limited")

	var chat1, chat2 int
	chatHandler := func(counter *int) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			*counter++
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"model":"rate-model","choices":[{"message":{"role":"assistant","content":"ok"}}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`)
		}
	}
	chatUpstream1 := httptest.NewServer(chatHandler(&chat1))
	defer chatUpstream1.Close()
	chatUpstream2 := httptest.NewServer(chatHandler(&chat2))
	defer chatUpstream2.Close()
	chatModel, err := e.llm.CreateModel(e.platformAdmin, service.ModelInput{
		Name: "rate-model", DisplayName: "Rate Model",
		InputPrice: 1, OutputPrice: 1, Currency: "CNY", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	chatChannel1, err := e.llm.CreateChannel(e.platformAdmin, service.ChannelInput{
		Name: "chat rate 1", Provider: "openai", BaseURL: chatUpstream1.URL,
		APIKey: "sk-chat-1", Status: "active",
		ModelLinks: []service.ChannelModelInput{{ModelID: chatModel.ID, RPM: 1}},
	}, testMeta)
	require.NoError(t, err)
	chatChannel2, err := e.llm.CreateChannel(e.platformAdmin, service.ChannelInput{
		Name: "chat rate 2", Provider: "openai", BaseURL: chatUpstream2.URL,
		APIKey: "sk-chat-2", Status: "active",
		ModelLinks: []service.ChannelModelInput{{ModelID: chatModel.ID}},
	}, testMeta)
	require.NoError(t, err)
	var storedChat model.Model
	require.NoError(t, e.db.First(&storedChat, chatModel.ID).Error)
	chatRequest := &dto.GeneralOpenAIRequest{
		Model:    "rate-model",
		Messages: []dto.Message{{Role: "user", Content: "ping"}},
	}
	items := []model.Model{storedChat}
	_, _, usedChannel, attempts, err := e.llm.ChatRoute(context.Background(), nil, items, chatRequest)
	require.NoError(t, err)
	require.Equal(t, chatChannel1.ID, usedChannel.ID)
	require.Equal(t, 1, attempts)
	require.Equal(t, 1, chat1)
	require.Zero(t, chat2)
	_, _, usedChannel, attempts, err = e.llm.ChatRoute(context.Background(), nil, items, chatRequest)
	require.NoError(t, err)
	require.Equal(t, chatChannel2.ID, usedChannel.ID, "a channel at its RPM limit falls back to the next channel")
	require.Equal(t, 1, attempts)
	require.Equal(t, 1, chat1)
	require.Equal(t, 1, chat2)

	var image1, image2 int
	imageHandler := func(counter *int) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			*counter++
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"created":1,"data":[{"url":"https://cdn.example.com/a.png"}]}`)
		}
	}
	imageUpstream1 := httptest.NewServer(imageHandler(&image1))
	defer imageUpstream1.Close()
	imageUpstream2 := httptest.NewServer(imageHandler(&image2))
	defer imageUpstream2.Close()
	imageModel, err := e.llm.CreateModel(e.platformAdmin, service.ModelInput{
		Name: "rate-image-model", DisplayName: "Rate Image Model", Type: model.ModelTypeImage,
		UnitPrice: 1, Currency: "CNY", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	imageChannel1, err := e.llm.CreateChannel(e.platformAdmin, service.ChannelInput{
		Name: "image rate 1", Provider: "openai", BaseURL: imageUpstream1.URL,
		APIKey: "sk-image-1", Status: "active",
		ModelLinks: []service.ChannelModelInput{{ModelID: imageModel.ID, RPM: 1}},
	}, testMeta)
	require.NoError(t, err)
	imageChannel2, err := e.llm.CreateChannel(e.platformAdmin, service.ChannelInput{
		Name: "image rate 2", Provider: "openai", BaseURL: imageUpstream2.URL,
		APIKey: "sk-image-2", Status: "active",
		ModelLinks: []service.ChannelModelInput{{ModelID: imageModel.ID}},
	}, testMeta)
	require.NoError(t, err)
	var storedImage model.Model
	require.NoError(t, e.db.First(&storedImage, imageModel.ID).Error)
	raw := []byte(`{"model":"rate-image-model","prompt":"a cat","n":1}`)
	imageRequest := &dto.ImageRequest{Model: "rate-image-model", Prompt: "a cat"}
	_, usedChannel, attempts, err = e.llm.ImageRoute(context.Background(), &storedImage, imageRequest, raw, 1)
	require.NoError(t, err)
	require.Equal(t, imageChannel1.ID, usedChannel.ID)
	require.Equal(t, 1, attempts)
	require.Equal(t, 1, image1)
	require.Zero(t, image2)
	_, usedChannel, attempts, err = e.llm.ImageRoute(context.Background(), &storedImage, imageRequest, raw, 1)
	require.NoError(t, err)
	require.Equal(t, imageChannel2.ID, usedChannel.ID, "an image channel at its RPM limit falls back too")
	require.Equal(t, 1, attempts)
	require.Equal(t, 1, image1)
	require.Equal(t, 1, image2)
}

// BYOK configuration is personal: credentials are encrypted at rest, names,
// models, fallback mappings and BYOK-only limits are validated per user, and
// scheduling follows the single strategy record (priority/weight/round robin).
func TestBYOKConfigurationEncryptionAndMatching(t *testing.T) {
	e := setupEnv(t)
	user := e.register(t, "byok_user")
	other := e.register(t, "byok_other")

	platformModel, err := e.llm.CreateModel(e.platformAdmin, service.ModelInput{
		Name: "platform-chat", DisplayName: "Platform Chat",
		InputPrice: 10, OutputPrice: 20, Currency: "CNY", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	platformModel2, err := e.llm.CreateModel(e.platformAdmin, service.ModelInput{
		Name: "platform-chat-2", DisplayName: "Platform Chat 2",
		InputPrice: 10, OutputPrice: 20, Currency: "CNY", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	imageModel, err := e.llm.CreateModel(e.platformAdmin, service.ModelInput{
		Name: "platform-image", DisplayName: "Platform Image", Type: model.ModelTypeImage,
		UnitPrice: 1, Currency: "CNY", Status: "active",
	}, testMeta)
	require.NoError(t, err)

	boolPtr := func(value bool) *bool { return &value }
	modelRow := func(name string) service.BYOKModelInput {
		return service.BYOKModelInput{Name: name, FallbackModelID: platformModel.ID}
	}

	initial, err := e.llm.GetBYOK(user)
	require.NoError(t, err)
	assert.Equal(t, model.BYOKStrategyPriority, initial.Strategy)
	assert.True(t, initial.Enabled, "BYOK routing is enabled by default")
	assert.True(t, initial.FallbackToPlatform, "all unavailable calls fall back to the platform by default")
	assert.Empty(t, initial.Routes)

	_, err = e.llm.UpdateBYOKSettings(user, service.BYOKSettingsInput{Strategy: "random"}, testMeta)
	requireCode(t, err, "invalid_byok_strategy")
	aliasView, err := e.llm.UpdateBYOKSettings(user, service.BYOKSettingsInput{Strategy: "weighted"}, testMeta)
	require.NoError(t, err)
	assert.Equal(t, model.BYOKStrategyWeight, aliasView.Strategy)
	_, err = e.llm.UpdateBYOKSettings(user, service.BYOKSettingsInput{Strategy: model.BYOKStrategyPriority}, testMeta)
	require.NoError(t, err)

	base := func(input service.BYOKRouteInput) service.BYOKRouteInput {
		if input.Name == "" {
			input.Name = "Invalid Relay"
		}
		if input.Provider == "" {
			input.Provider = "openai"
		}
		if input.BaseURL == "" {
			input.BaseURL = "https://relay.example.com/v1"
		}
		if input.APIKey == "" {
			input.APIKey = "sk-invalid-secret-1234"
		}
		return input
	}
	_, err = e.llm.CreateBYOKRoute(user, base(service.BYOKRouteInput{
		Models: []service.BYOKModelInput{{Name: "bad model!", FallbackModelID: platformModel.ID}},
	}), testMeta)
	requireCode(t, err, "invalid_byok_model_name")
	_, err = e.llm.CreateBYOKRoute(user, base(service.BYOKRouteInput{Models: nil}), testMeta)
	requireCode(t, err, "byok_models_required")
	_, err = e.llm.CreateBYOKRoute(user, service.BYOKRouteInput{
		Name: "Invalid Relay", BaseURL: "https://relay.example.com/v1",
		Models: []service.BYOKModelInput{modelRow("custom-model")},
	}, testMeta)
	requireCode(t, err, "invalid_api_key")
	tooMany := make([]service.BYOKModelInput, 0, 101)
	for i := range 101 {
		tooMany = append(tooMany, modelRow(fmt.Sprintf("model-%d", i)))
	}
	_, err = e.llm.CreateBYOKRoute(user, base(service.BYOKRouteInput{Models: tooMany}), testMeta)
	requireCode(t, err, "too_many_byok_models")
	_, err = e.llm.CreateBYOKRoute(user, base(service.BYOKRouteInput{
		Models: []service.BYOKModelInput{{Name: "custom-model"}},
	}), testMeta)
	requireCode(t, err, "byok_fallback_required")
	_, err = e.llm.CreateBYOKRoute(user, base(service.BYOKRouteInput{
		Models: []service.BYOKModelInput{{Name: "custom-model", FallbackModelID: imageModel.ID}},
	}), testMeta)
	requireCode(t, err, "invalid_byok_fallback_model")
	_, err = e.llm.CreateBYOKRoute(user, base(service.BYOKRouteInput{
		Models: []service.BYOKModelInput{{Name: "custom-model", FallbackModelID: platformModel.ID, RPM: service.MaxTrafficRPM + 1}},
	}), testMeta)
	requireCode(t, err, "invalid_byok_rpm")
	_, err = e.llm.CreateBYOKRoute(user, base(service.BYOKRouteInput{
		Models: []service.BYOKModelInput{{Name: "custom-model", FallbackModelID: platformModel.ID, TPM: service.MaxTrafficTPM + 1}},
	}), testMeta)
	requireCode(t, err, "invalid_byok_tpm")
	_, err = e.llm.CreateBYOKRoute(user, base(service.BYOKRouteInput{
		Models: []service.BYOKModelInput{{Name: "custom-model", FallbackModelID: platformModel.ID, BillingMode: "minute"}},
	}), testMeta)
	requireCode(t, err, "invalid_billing_mode")
	_, err = e.llm.CreateBYOKRoute(user, base(service.BYOKRouteInput{
		Models: []service.BYOKModelInput{{Name: "custom-model", FallbackModelID: platformModel.ID, InputPrice: -1}},
	}), testMeta)
	requireCode(t, err, "invalid_price")
	_, err = e.llm.CreateBYOKRoute(user, base(service.BYOKRouteInput{
		Models: []service.BYOKModelInput{{Name: "custom-model", FallbackModelID: platformModel.ID, OutputPrice: 10000001}},
	}), testMeta)
	requireCode(t, err, "invalid_price")
	_, err = e.llm.CreateBYOKRoute(user, base(service.BYOKRouteInput{
		Models: []service.BYOKModelInput{{Name: "custom-model", FallbackModelID: platformModel.ID, UnitPrice: -1}},
	}), testMeta)
	requireCode(t, err, "invalid_unit_price")
	_, err = e.llm.CreateBYOKRoute(user, base(service.BYOKRouteInput{
		Models: []service.BYOKModelInput{{Name: "custom-model", FallbackModelID: platformModel.ID, Currency: "EUR"}},
	}), testMeta)
	requireCode(t, err, "invalid_currency")
	_, err = e.llm.CreateBYOKRoute(user, base(service.BYOKRouteInput{
		Models: []service.BYOKModelInput{modelRow("custom-model"), modelRow("CUSTOM-MODEL")},
	}), testMeta)
	requireCode(t, err, "duplicate_byok_model")

	primary, err := e.llm.CreateBYOKRoute(user, service.BYOKRouteInput{
		Name: "Primary Relay", Provider: " Openai ", BaseURL: "https://relay.example.com/v1/",
		APIKey: "sk-primary-secret-9876",
		Models: []service.BYOKModelInput{
			{
				Name: "custom-model", FallbackModelID: platformModel.ID, RPM: 10, TPM: 1000,
				BillingMode: " TOKEN ", InputPrice: 2.5, OutputPrice: 5, UnitPrice: 1, Currency: " usd ",
			},
			{Name: "extra-model", FallbackModelID: platformModel.ID},
		},
	}, testMeta)
	require.NoError(t, err)
	assert.Equal(t, "Primary Relay", primary.Name)
	assert.Equal(t, "openai", primary.Provider)
	assert.Equal(t, model.ChannelProtocolOpenAI, primary.Protocol)
	assert.Equal(t, "https://relay.example.com/v1", primary.BaseURL)
	assert.Equal(t, "9876", primary.APIKeySuffix)
	assert.True(t, primary.Enabled)
	require.Len(t, primary.Models, 2)
	assert.Equal(t, "custom-model", primary.Models[0].Name)
	assert.Equal(t, platformModel.ID, primary.Models[0].FallbackModelID)
	assert.Equal(t, "platform-chat", primary.Models[0].FallbackModelName)
	assert.Equal(t, "Platform Chat", primary.Models[0].FallbackModelDisplayName)
	assert.Equal(t, 10, primary.Models[0].RPM)
	assert.Equal(t, 1000, primary.Models[0].TPM)
	assert.Equal(t, model.BillingModeToken, primary.Models[0].BillingMode)
	assert.Equal(t, 2.5, primary.Models[0].InputPrice)
	assert.Equal(t, 5.0, primary.Models[0].OutputPrice)
	assert.Equal(t, 1.0, primary.Models[0].UnitPrice)
	assert.Equal(t, "USD", primary.Models[0].Currency)
	assert.Equal(t, "extra-model", primary.Models[1].Name)
	assert.Equal(t, model.BillingModeToken, primary.Models[1].BillingMode, "an omitted billing mode defaults to tokens")
	assert.Equal(t, "CNY", primary.Models[1].Currency, "an omitted currency defaults to CNY")

	var storedPrimary model.BYOKRoute
	require.NoError(t, e.db.First(&storedPrimary, primary.ID).Error)
	assert.NotEqual(t, "sk-primary-secret-9876", storedPrimary.APIKeyEncrypted)
	assert.NotContains(t, storedPrimary.APIKeyEncrypted, "sk-primary-secret")
	assert.NotContains(t, fmt.Sprintf("%+v", primary), "sk-primary-secret")
	var auditEntry model.AuditLog
	require.NoError(t, e.db.Where("action = ? AND metadata::jsonb->>'name' = ?", "byok.create", "Primary Relay").First(&auditEntry).Error)
	assert.NotContains(t, auditEntry.Metadata, "sk-primary-secret", "BYOK credentials must never reach the audit log")
	unenrolled, err := e.llm.GetBYOK(user)
	require.NoError(t, err)
	assert.Empty(t, unenrolled.Targets, "a new relay is not pre-selected in the scheduling record")

	_, err = e.llm.CreateBYOKRoute(user, base(service.BYOKRouteInput{
		Name: "primary relay", Models: []service.BYOKModelInput{modelRow("custom-model")},
	}), testMeta)
	requireCode(t, err, "byok_name_taken")

	otherRoute, err := e.llm.CreateBYOKRoute(other, service.BYOKRouteInput{
		Name: "Primary Relay", Provider: "openai", BaseURL: "https://other.example.com/v1",
		APIKey: "sk-other-secret-5555", Models: []service.BYOKModelInput{modelRow("other-model")},
	}, testMeta)
	require.NoError(t, err, "another user may reuse the same display name")
	_, err = e.llm.UpdateBYOKRoute(other, primary.ID, service.BYOKRouteInput{
		Name: "Stolen", Provider: "openai", BaseURL: "https://other.example.com/v1",
		APIKey: "sk-stolen", Models: []service.BYOKModelInput{modelRow("other-model")},
	}, testMeta)
	requireCode(t, err, "not_found")
	err = e.llm.DeleteBYOKRoute(other, primary.ID, testMeta)
	requireCode(t, err, "not_found")
	otherView, err := e.llm.GetBYOK(other)
	require.NoError(t, err)
	require.Len(t, otherView.Routes, 1)
	assert.Equal(t, otherRoute.ID, otherView.Routes[0].ID)

	// The same custom model must always map to the same platform model across
	// all of a user's relays.
	_, err = e.llm.CreateBYOKRoute(user, base(service.BYOKRouteInput{
		Name: "Conflicting Relay", Models: []service.BYOKModelInput{
			{Name: "custom-model", FallbackModelID: platformModel2.ID},
		},
	}), testMeta)
	requireCode(t, err, "byok_model_mapping_conflict")

	_, err = e.llm.UpdateBYOKRoute(user, primary.ID, service.BYOKRouteInput{
		Name: "Changed Primary", Provider: "openai", BaseURL: "https://relay.example.com/v1",
		APIKey: "", Models: []service.BYOKModelInput{
			{Name: "custom-model", FallbackModelID: imageModel.ID},
			{Name: "extra-model", FallbackModelID: platformModel.ID},
		},
	}, testMeta)
	requireCode(t, err, "invalid_byok_fallback_model")
	var unchanged model.BYOKRoute
	require.NoError(t, e.db.First(&unchanged, primary.ID).Error)
	assert.Equal(t, "Primary Relay", unchanged.Name, "a failed update rolls back the whole transaction")
	assert.Equal(t, storedPrimary.APIKeyEncrypted, unchanged.APIKeyEncrypted)

	updated, err := e.llm.UpdateBYOKRoute(user, primary.ID, service.BYOKRouteInput{
		Name: "Primary Relay", Provider: "openai", BaseURL: "https://relay.example.com/v1",
		APIKey: "",
		Models: []service.BYOKModelInput{
			{
				Name: "custom-model", FallbackModelID: platformModel.ID, RPM: 10, TPM: 1000,
				BillingMode: model.BillingModeDuration, UnitPrice: 0.5, Currency: "cny",
			},
			{Name: "extra-model", FallbackModelID: platformModel.ID},
		},
	}, testMeta)
	require.NoError(t, err)
	assert.Equal(t, "9876", updated.APIKeySuffix)
	require.Len(t, updated.Models, 2)
	assert.Equal(t, platformModel.ID, updated.Models[0].FallbackModelID)
	assert.Equal(t, 10, updated.Models[0].RPM)
	assert.Equal(t, 1000, updated.Models[0].TPM)
	assert.Equal(t, model.BillingModeDuration, updated.Models[0].BillingMode)
	assert.Equal(t, 0.5, updated.Models[0].UnitPrice)
	assert.Equal(t, "CNY", updated.Models[0].Currency)
	var preserved model.BYOKRoute
	require.NoError(t, e.db.First(&preserved, primary.ID).Error)
	assert.Equal(t, storedPrimary.APIKeyEncrypted, preserved.APIKeyEncrypted, "an empty API key on update keeps the stored credential")

	secondary, err := e.llm.CreateBYOKRoute(user, service.BYOKRouteInput{
		Name: "Secondary Relay", Provider: "openai", BaseURL: "https://secondary.example.com/v1",
		APIKey: "sk-secondary-secret-1111",
		Models: []service.BYOKModelInput{modelRow("custom-model")},
	}, testMeta)
	require.NoError(t, err)

	disabled := false
	paused, err := e.llm.CreateBYOKRoute(user, service.BYOKRouteInput{
		Name: "Paused Relay", Provider: "openai", BaseURL: "https://paused.example.com/v1",
		APIKey: "sk-paused-secret-2222", Enabled: &disabled,
		Models: []service.BYOKModelInput{modelRow("custom-model")},
	}, testMeta)
	require.NoError(t, err)
	assert.False(t, paused.Enabled)

	target := func(byokID int64, priority, weight int) service.BYOKSettingTargetInput {
		return service.BYOKSettingTargetInput{BYOKID: byokID, Priority: priority, Weight: weight}
	}
	_, err = e.llm.UpdateBYOKSettings(user, service.BYOKSettingsInput{
		Targets: []service.BYOKSettingTargetInput{target(primary.ID, 0, 100), target(primary.ID, 1, 100)},
	}, testMeta)
	requireCode(t, err, "duplicate_byok_target")
	_, err = e.llm.UpdateBYOKSettings(user, service.BYOKSettingsInput{
		Targets: []service.BYOKSettingTargetInput{target(999999, 0, 100)},
	}, testMeta)
	requireCode(t, err, "invalid_byok_target")
	_, err = e.llm.UpdateBYOKSettings(user, service.BYOKSettingsInput{
		Targets: []service.BYOKSettingTargetInput{target(otherRoute.ID, 0, 100)},
	}, testMeta)
	requireCode(t, err, "invalid_byok_target")
	_, err = e.llm.UpdateBYOKSettings(user, service.BYOKSettingsInput{
		Targets: []service.BYOKSettingTargetInput{target(primary.ID, -1, 100)},
	}, testMeta)
	requireCode(t, err, "invalid_byok_priority")
	_, err = e.llm.UpdateBYOKSettings(user, service.BYOKSettingsInput{
		Targets: []service.BYOKSettingTargetInput{target(primary.ID, 10001, 100)},
	}, testMeta)
	requireCode(t, err, "invalid_byok_priority")
	_, err = e.llm.UpdateBYOKSettings(user, service.BYOKSettingsInput{
		Targets: []service.BYOKSettingTargetInput{target(primary.ID, 0, 0)},
	}, testMeta)
	requireCode(t, err, "invalid_byok_weight")
	_, err = e.llm.UpdateBYOKSettings(user, service.BYOKSettingsInput{
		Targets: []service.BYOKSettingTargetInput{target(primary.ID, 0, 10001)},
	}, testMeta)
	requireCode(t, err, "invalid_byok_weight")
	tooManyTargets := make([]service.BYOKSettingTargetInput, 0, 21)
	for i := range 21 {
		tooManyTargets = append(tooManyTargets, target(int64(i+1), i, 100))
	}
	_, err = e.llm.UpdateBYOKSettings(user, service.BYOKSettingsInput{Targets: tooManyTargets}, testMeta)
	requireCode(t, err, "too_many_byok_targets")

	fullTokenView, err := e.llm.CreateUserToken(user, service.TokenInput{Name: "BYOK full"}, testMeta)
	require.NoError(t, err)
	fullToken, err := e.llm.ResolveToken(fullTokenView.Key)
	require.NoError(t, err)

	match, err := e.llm.MatchBYOK(fullToken, "custom-model")
	require.NoError(t, err)
	require.NotNil(t, match)
	assert.True(t, match.FallbackToPlatform)
	assert.Equal(t, platformModel.ID, match.FallbackModelID)
	assert.Empty(t, match.Candidates, "relays are only scheduled after manual selection")
	_, err = e.llm.UpdateBYOKSettings(user, service.BYOKSettingsInput{
		Targets: []service.BYOKSettingTargetInput{
			target(primary.ID, 20, 300),
			target(secondary.ID, 5, 100),
		},
	}, testMeta)
	require.NoError(t, err)
	match, err = e.llm.MatchBYOK(fullToken, "custom-model")
	require.NoError(t, err)
	require.NotNil(t, match)
	require.Len(t, match.Candidates, 2, "disabled relays are skipped")
	assert.Equal(t, primary.ID, match.Candidates[0].Route.ID)
	assert.Equal(t, secondary.ID, match.Candidates[1].Route.ID)

	_, err = e.llm.SetBYOKRouteEnabled(user, paused.ID, true, testMeta)
	require.NoError(t, err)
	configured, err := e.llm.UpdateBYOKSettings(user, service.BYOKSettingsInput{
		Targets: []service.BYOKSettingTargetInput{
			target(paused.ID, 0, 500),
			target(secondary.ID, 5, 100),
			target(primary.ID, 20, 300),
		},
	}, testMeta)
	require.NoError(t, err)
	require.Len(t, configured.Targets, 3)
	assert.Equal(t, primary.ID, configured.Targets[0].BYOKID)
	assert.Equal(t, secondary.ID, configured.Targets[1].BYOKID)
	assert.Equal(t, paused.ID, configured.Targets[2].BYOKID)
	assert.Equal(t, 500, configured.Targets[2].Weight)
	match, err = e.llm.MatchBYOK(fullToken, "CUSTOM-MODEL")
	require.NoError(t, err)
	require.NotNil(t, match)
	require.Len(t, match.Candidates, 3)
	assert.Equal(t, primary.ID, match.Candidates[0].Route.ID, "higher priority number runs first")
	assert.Equal(t, secondary.ID, match.Candidates[1].Route.ID)
	assert.Equal(t, paused.ID, match.Candidates[2].Route.ID)

	_, err = e.llm.UpdateBYOKSettings(user, service.BYOKSettingsInput{Strategy: model.BYOKStrategyRoundRobin}, testMeta)
	require.NoError(t, err)
	order := func(candidates []service.BYOKCandidate) []int64 {
		out := make([]int64, 0, len(candidates))
		for _, candidate := range candidates {
			out = append(out, candidate.Route.ID)
		}
		return out
	}
	match, err = e.llm.MatchBYOK(fullToken, "custom-model")
	require.NoError(t, err)
	assert.Equal(t, []int64{paused.ID, primary.ID, secondary.ID}, order(match.Candidates))
	match, err = e.llm.MatchBYOK(fullToken, "custom-model")
	require.NoError(t, err)
	assert.Equal(t, []int64{primary.ID, secondary.ID, paused.ID}, order(match.Candidates))
	match, err = e.llm.MatchBYOK(fullToken, "custom-model")
	require.NoError(t, err)
	assert.Equal(t, []int64{secondary.ID, paused.ID, primary.ID}, order(match.Candidates))

	_, err = e.llm.SetBYOKRouteEnabled(user, paused.ID, false, testMeta)
	require.NoError(t, err)
	_, err = e.llm.UpdateBYOKSettings(user, service.BYOKSettingsInput{
		Strategy: model.BYOKStrategyWeight,
		Targets: []service.BYOKSettingTargetInput{
			target(secondary.ID, 5, 1),
			target(primary.ID, 20, 10000),
		},
	}, testMeta)
	require.NoError(t, err)
	firstPrimary := 0
	for range 10 {
		match, err = e.llm.MatchBYOK(fullToken, "custom-model")
		require.NoError(t, err)
		require.Len(t, match.Candidates, 2)
		if match.Candidates[0].Route.ID == primary.ID {
			firstPrimary++
		}
	}
	assert.GreaterOrEqual(t, firstPrimary, 8, "weighted scheduling favors the higher weight relay")

	now := time.Now()
	require.NoError(t, e.db.Create(&[]model.UsageLog{
		{UserID: user.ID, ModelName: "custom-model", ChannelName: "Secondary Relay", BillingSource: service.BillingSourceBYOK, Status: "error", CreatedAt: now},
		{UserID: user.ID, ModelName: "custom-model", ChannelName: "Secondary Relay", BillingSource: service.BillingSourceBYOK, Status: "error", CreatedAt: now},
		{UserID: user.ID, ModelName: "custom-model", ChannelName: "Primary Relay", BillingSource: service.BillingSourceBYOK, Status: "success", CreatedAt: now},
	}).Error)
	_, err = e.llm.UpdateBYOKSettings(user, service.BYOKSettingsInput{
		Strategy: model.BYOKStrategyStability,
		Targets: []service.BYOKSettingTargetInput{
			target(secondary.ID, 20, 100),
			target(primary.ID, 0, 100),
		},
	}, testMeta)
	require.NoError(t, err)
	match, err = e.llm.MatchBYOK(fullToken, "custom-model")
	require.NoError(t, err)
	require.Len(t, match.Candidates, 2)
	assert.Equal(t, primary.ID, match.Candidates[0].Route.ID, "stability prefers the relay with the best recent success rate")

	cleared, err := e.llm.UpdateBYOKSettings(user, service.BYOKSettingsInput{Targets: []service.BYOKSettingTargetInput{}}, testMeta)
	require.NoError(t, err)
	assert.Empty(t, cleared.Targets, "an explicit empty target list clears selection")
	match, err = e.llm.MatchBYOK(fullToken, "custom-model")
	require.NoError(t, err)
	require.NotNil(t, match)
	assert.Empty(t, match.Candidates, "no selected targets skips BYOK relays")
	_, err = e.llm.UpdateBYOKSettings(user, service.BYOKSettingsInput{
		Strategy: model.BYOKStrategyPriority,
		Targets: []service.BYOKSettingTargetInput{
			target(primary.ID, 0, 100),
			target(secondary.ID, 1, 100),
		},
	}, testMeta)
	require.NoError(t, err)

	view, err := e.llm.UpdateBYOKSettings(user, service.BYOKSettingsInput{
		Strategy: model.BYOKStrategyPriority, Enabled: boolPtr(false), FallbackToPlatform: boolPtr(true),
	}, testMeta)
	require.NoError(t, err)
	assert.False(t, view.Enabled)
	match, err = e.llm.MatchBYOK(fullToken, "custom-model")
	require.NoError(t, err)
	require.NotNil(t, match)
	assert.Empty(t, match.Candidates, "disabled scheduling skips all BYOK relays")
	assert.Equal(t, platformModel.ID, match.FallbackModelID)

	view, err = e.llm.UpdateBYOKSettings(user, service.BYOKSettingsInput{
		Strategy: model.BYOKStrategyPriority, Enabled: boolPtr(true), FallbackToPlatform: boolPtr(false),
	}, testMeta)
	require.NoError(t, err)
	assert.False(t, view.FallbackToPlatform)
	match, err = e.llm.MatchBYOK(fullToken, "custom-model")
	require.NoError(t, err)
	require.NotNil(t, match)
	assert.False(t, match.FallbackToPlatform)
	assert.Len(t, match.Candidates, 2)
	_, err = e.llm.UpdateBYOKSettings(user, service.BYOKSettingsInput{
		Strategy: model.BYOKStrategyPriority, Enabled: boolPtr(true), FallbackToPlatform: boolPtr(true),
	}, testMeta)
	require.NoError(t, err)

	blockedTokenView, err := e.llm.CreateUserToken(user, service.TokenInput{
		Name: "Other models only", AllowedModels: []string{"other-model"},
	}, testMeta)
	require.NoError(t, err)
	blockedToken, err := e.llm.ResolveToken(blockedTokenView.Key)
	require.NoError(t, err)
	_, err = e.llm.MatchBYOK(blockedToken, "custom-model")
	requireCode(t, err, "model_not_found")

	customOnlyView, err := e.llm.CreateUserToken(user, service.TokenInput{
		Name: "Custom model only", AllowedModels: []string{"custom-model"},
	}, testMeta)
	require.NoError(t, err)
	customOnly, err := e.llm.ResolveToken(customOnlyView.Key)
	require.NoError(t, err)
	match, err = e.llm.MatchBYOK(customOnly, "custom-model")
	require.NoError(t, err)
	require.NotNil(t, match)
	_, err = e.llm.ResolveBYOKFallback(customOnly, platformModel.ID)
	requireCode(t, err, "model_not_found")

	fallbackItem, err := e.llm.ResolveBYOKFallback(fullToken, platformModel.ID)
	require.NoError(t, err)
	assert.Equal(t, platformModel.ID, fallbackItem.ID)

	org, err := e.admin.CreateOrganization(e.platformAdmin, "BYOK Org", "", user.ID, testMeta)
	require.NoError(t, err)
	orgTokenView, err := e.llm.CreateToken(user, org.ID, service.TokenInput{Name: "Org key"}, testMeta)
	require.NoError(t, err)
	orgToken, err := e.llm.ResolveToken(orgTokenView.Key)
	require.NoError(t, err)
	assert.Equal(t, org.ID, orgToken.OrganizationID)
	orgMatch, err := e.llm.MatchBYOK(orgToken, "custom-model")
	require.NoError(t, err)
	assert.Nil(t, orgMatch, "organization tokens never use personal BYOK relays")
	_, err = e.llm.ResolveBYOKFallback(orgToken, platformModel.ID)
	requireCode(t, err, "model_not_found")

	otherTokenView, err := e.llm.CreateUserToken(other, service.TokenInput{Name: "Other key"}, testMeta)
	require.NoError(t, err)
	otherToken, err := e.llm.ResolveToken(otherTokenView.Key)
	require.NoError(t, err)
	otherMatch, err := e.llm.MatchBYOK(otherToken, "custom-model")
	require.NoError(t, err)
	assert.Nil(t, otherMatch)
	_, err = e.llm.UpdateBYOKSettings(other, service.BYOKSettingsInput{
		Targets: []service.BYOKSettingTargetInput{{BYOKID: otherRoute.ID, Priority: 100, Weight: 100}},
	}, testMeta)
	require.NoError(t, err)
	otherOwnMatch, err := e.llm.MatchBYOK(otherToken, "other-model")
	require.NoError(t, err)
	require.NotNil(t, otherOwnMatch)
	require.Len(t, otherOwnMatch.Candidates, 1)
	assert.Equal(t, otherRoute.ID, otherOwnMatch.Candidates[0].Route.ID)

	require.NoError(t, e.llm.DeleteBYOKRoute(user, secondary.ID, testMeta))
	_, err = e.llm.UpdateBYOKRoute(user, secondary.ID, service.BYOKRouteInput{
		Name: "Secondary Relay", BaseURL: "https://secondary.example.com/v1",
		APIKey: "", Models: []service.BYOKModelInput{modelRow("custom-model")},
	}, testMeta)
	requireCode(t, err, "not_found")
	match, err = e.llm.MatchBYOK(fullToken, "custom-model")
	require.NoError(t, err)
	require.NotNil(t, match)
	require.Len(t, match.Candidates, 1)
	assert.Equal(t, primary.ID, match.Candidates[0].Route.ID)
	fallbackItem, err = e.llm.ResolveBYOKFallback(fullToken, platformModel.ID)
	require.NoError(t, err, "primary still serves the model mapping")
	assert.Equal(t, platformModel.ID, fallbackItem.ID)

	rotated, err := e.llm.UpdateBYOKRoute(user, primary.ID, service.BYOKRouteInput{
		Name: "Primary Relay", Provider: "openai", BaseURL: "https://relay.example.com/v1",
		APIKey: "sk-rotated-secret-abcd",
		Models: []service.BYOKModelInput{modelRow("custom-model"), modelRow("extra-model")},
	}, testMeta)
	require.NoError(t, err)
	assert.Equal(t, "abcd", rotated.APIKeySuffix)
	var rotatedRow model.BYOKRoute
	require.NoError(t, e.db.First(&rotatedRow, primary.ID).Error)
	assert.NotEqual(t, storedPrimary.APIKeyEncrypted, rotatedRow.APIKeyEncrypted)
	assert.NotContains(t, rotatedRow.APIKeyEncrypted, "sk-rotated-secret")

	require.NoError(t, e.llm.DeleteBYOKRoute(user, primary.ID, testMeta))
	match, err = e.llm.MatchBYOK(fullToken, "custom-model")
	require.NoError(t, err)
	require.NotNil(t, match, "disabled paused relay still supplies the fallback mapping")
	assert.Empty(t, match.Candidates)
	require.NoError(t, e.llm.DeleteBYOKRoute(user, paused.ID, testMeta))
	match, err = e.llm.MatchBYOK(fullToken, "custom-model")
	require.NoError(t, err)
	assert.Nil(t, match, "no route serves the model after every relay is deleted")
}

// Token chat routes BYOK calls through the user's relays, records one zero-cost
// call-log row, retries the next relay and falls back to the mapped platform
// model by default (or fails when fallback is disabled). Platform fallback runs
// the original platform flow: balance check, billing and traffic control.
// Streaming follows the same accounting and fallback rules.
func TestBYOKTokenChatLogsZeroChargeAndFallsBack(t *testing.T) {
	e := setupEnv(t)
	user := e.register(t, "byok_caller")

	var failingHits int
	var failingAuth, failingModel string
	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		failingHits++
		failingAuth = r.Header.Get("Authorization")
		var body struct {
			Model string `json:"model"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		failingModel = body.Model
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = io.WriteString(w, `{"error":{"message":"relay unavailable","type":"server_error"}}`)
	}))
	defer failing.Close()

	var healthyHits int
	var healthyAuth, healthyModel string
	healthy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		healthyHits++
		healthyAuth = r.Header.Get("Authorization")
		var body struct {
			Model  string `json:"model"`
			Stream bool   `json:"stream"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		healthyModel = body.Model
		if body.Stream {
			w.Header().Set("Content-Type", "text/event-stream")
			flusher, ok := w.(http.Flusher)
			if !ok {
				http.Error(w, "streaming unsupported", http.StatusInternalServerError)
				return
			}
			for _, line := range []string{
				`data: {"id":"chatcmpl-byok-stream","object":"chat.completion.chunk","created":1,"model":"custom-model","choices":[{"index":0,"delta":{"role":"assistant","content":"Hel"}}]}`,
				``,
				`data: {"id":"chatcmpl-byok-stream","object":"chat.completion.chunk","created":1,"model":"custom-model","choices":[{"index":0,"delta":{"content":"lo"},"finish_reason":"stop"}]}`,
				``,
				`data: {"id":"chatcmpl-byok-stream","object":"chat.completion.chunk","created":1,"model":"custom-model","choices":[],"usage":{"prompt_tokens":6,"completion_tokens":2,"total_tokens":8}}`,
				``,
				`data: [DONE]`,
				``,
			} {
				_, _ = io.WriteString(w, line+"\n")
				flusher.Flush()
			}
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"chatcmpl-byok","object":"chat.completion","created":1,"model":"custom-model","choices":[{"index":0,"message":{"role":"assistant","content":"from byok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":7,"completion_tokens":3,"total_tokens":10}}`)
	}))
	defer healthy.Close()

	var platformHits int
	var platformAuth, platformModelName string
	platform := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		platformHits++
		platformAuth = r.Header.Get("Authorization")
		var body struct {
			Model  string `json:"model"`
			Stream bool   `json:"stream"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		platformModelName = body.Model
		if body.Stream {
			w.Header().Set("Content-Type", "text/event-stream")
			flusher, ok := w.(http.Flusher)
			if !ok {
				http.Error(w, "streaming unsupported", http.StatusInternalServerError)
				return
			}
			for _, line := range []string{
				`data: {"id":"chatcmpl-platform-stream","object":"chat.completion.chunk","created":1,"model":"platform-chat","choices":[{"index":0,"delta":{"role":"assistant","content":"plat"}}]}`,
				``,
				`data: {"id":"chatcmpl-platform-stream","object":"chat.completion.chunk","created":1,"model":"platform-chat","choices":[{"index":0,"delta":{"content":"form"},"finish_reason":"stop"}]}`,
				``,
				`data: {"id":"chatcmpl-platform-stream","object":"chat.completion.chunk","created":1,"model":"platform-chat","choices":[],"usage":{"prompt_tokens":100,"completion_tokens":50,"total_tokens":150}}`,
				``,
				`data: [DONE]`,
				``,
			} {
				_, _ = io.WriteString(w, line+"\n")
				flusher.Flush()
			}
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"chatcmpl-platform","object":"chat.completion","created":1,"model":"platform-chat","choices":[{"index":0,"message":{"role":"assistant","content":"from platform"},"finish_reason":"stop"}],"usage":{"prompt_tokens":100,"completion_tokens":50,"total_tokens":150}}`)
	}))
	defer platform.Close()

	platformChannel, err := e.llm.CreateChannel(e.platformAdmin, service.ChannelInput{
		Name: "Platform Upstream", Provider: "openai", BaseURL: platform.URL + "/v1", APIKey: "sk-platform-secret", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	platformModel, err := e.llm.CreateModel(e.platformAdmin, service.ModelInput{
		Name: "platform-chat", DisplayName: "Platform Chat",
		InputPrice: 10, OutputPrice: 20, Currency: "CNY", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	linkModels(t, e, platformChannel, platformModel.ID)

	boolPtr := func(value bool) *bool { return &value }
	modelRow := func(name string) service.BYOKModelInput {
		return service.BYOKModelInput{Name: name, FallbackModelID: platformModel.ID}
	}
	failingRoute, err := e.llm.CreateBYOKRoute(user, service.BYOKRouteInput{
		Name: "Failing Relay", Provider: "openai", BaseURL: failing.URL + "/v1",
		APIKey: "sk-byok-failing-secret",
		Models: []service.BYOKModelInput{modelRow("custom-model")},
	}, testMeta)
	require.NoError(t, err)
	healthyRoute, err := e.llm.CreateBYOKRoute(user, service.BYOKRouteInput{
		Name: "Healthy Relay", Provider: "openai", BaseURL: healthy.URL + "/v1",
		APIKey: "sk-byok-healthy-secret",
		Models: []service.BYOKModelInput{modelRow("custom-model")},
	}, testMeta)
	require.NoError(t, err)
	_, err = e.llm.UpdateBYOKSettings(user, service.BYOKSettingsInput{
		Targets: []service.BYOKSettingTargetInput{
			{BYOKID: failingRoute.ID, Priority: 20, Weight: 100},
			{BYOKID: healthyRoute.ID, Priority: 10, Weight: 100},
		},
	}, testMeta)
	require.NoError(t, err)

	tokenView, err := e.llm.CreateUserToken(user, service.TokenInput{Name: "BYOK caller"}, testMeta)
	require.NoError(t, err)
	tokenKey := tokenView.Key

	cfg := e.config
	cfg.EncryptionKey = []byte("test-secret")
	cfg.CSRFSecret = []byte("test-csrf-secret")
	cfg.ChatTimeout = 10 * time.Second
	cfg.ChatRPM = 30
	cfg.USDToCNYRate = 7.2
	handler := portalapi.New(cfg, e.db).Handler()

	postChat := func(payload string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/chat/completions", strings.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+tokenKey)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
	usageCount := func() int64 {
		var count int64
		require.NoError(t, e.db.Model(&model.UsageLog{}).Where("user_id = ?", user.ID).Count(&count).Error)
		return count
	}
	latestLog := func() model.UsageLog {
		var entry model.UsageLog
		require.NoError(t, e.db.Where("user_id = ?", user.ID).Order("id DESC").First(&entry).Error)
		return entry
	}
	balance := func() int64 {
		var row model.User
		require.NoError(t, e.db.First(&row, user.ID).Error)
		return row.BalanceMicros
	}
	type chatResponse struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}

	beforeLogs := usageCount()
	rec := postChat(`{"model":"custom-model","messages":[{"role":"user","content":"hello"}]}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var response chatResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &response))
	require.Len(t, response.Choices, 1)
	assert.Equal(t, "from byok", response.Choices[0].Message.Content)
	assert.Equal(t, 1, failingHits)
	assert.Equal(t, "Bearer sk-byok-failing-secret", failingAuth)
	assert.Equal(t, "custom-model", failingModel)
	assert.Equal(t, 1, healthyHits)
	assert.Equal(t, "Bearer sk-byok-healthy-secret", healthyAuth)
	assert.Equal(t, "custom-model", healthyModel)
	assert.Zero(t, platformHits)
	assert.Equal(t, beforeLogs+1, usageCount())
	entry := latestLog()
	assert.Equal(t, service.BillingSourceBYOK, entry.BillingSource)
	assert.Zero(t, entry.CostMicros)
	assert.Zero(t, entry.ChargedMicros)
	assert.Equal(t, "custom-model", entry.ModelName)
	assert.Equal(t, "custom-model", entry.RequestedModel)
	assert.Zero(t, entry.ModelID)
	assert.Zero(t, entry.ChannelID)
	assert.Equal(t, "Healthy Relay", entry.ChannelName)
	assert.Equal(t, "openai", entry.ChannelProvider)
	assert.Equal(t, 2, entry.RoutingAttempts)
	assert.Equal(t, 7, entry.PromptTokens)
	assert.Equal(t, 3, entry.CompletionTokens)
	assert.Equal(t, service.CallStatusSuccess, entry.Status)
	assert.Equal(t, http.StatusOK, entry.HTTPStatus)
	assert.Zero(t, balance(), "BYOK calls need no platform balance and never debit one")

	beforeLogs = usageCount()
	rec = postChat(`{"model":"custom-model","stream":true,"messages":[{"role":"user","content":"hello"}]}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Header().Get("Content-Type"), "text/event-stream")
	streamBody := rec.Body.String()
	assert.Contains(t, streamBody, "Hel")
	assert.Contains(t, streamBody, "lo")
	assert.Contains(t, streamBody, "[DONE]")
	assert.Equal(t, 2, failingHits)
	assert.Equal(t, 2, healthyHits)
	assert.Zero(t, platformHits)
	assert.Equal(t, beforeLogs+1, usageCount())
	entry = latestLog()
	assert.Equal(t, service.BillingSourceBYOK, entry.BillingSource)
	assert.True(t, entry.IsStream)
	assert.Zero(t, entry.CostMicros)
	assert.Zero(t, entry.ChargedMicros)
	assert.Equal(t, service.CallStatusSuccess, entry.Status)
	assert.Equal(t, "Healthy Relay", entry.ChannelName)
	assert.Equal(t, 2, entry.RoutingAttempts)
	assert.Equal(t, 6, entry.PromptTokens)
	assert.Equal(t, 2, entry.CompletionTokens)
	assert.Zero(t, balance())

	_, err = e.llm.SetBYOKRouteEnabled(user, healthyRoute.ID, false, testMeta)
	require.NoError(t, err)
	// Default fallback is enabled: the failing relay triggers the platform
	// fallback, which must still pass the original balance check.
	beforeLogs = usageCount()
	failingBefore := failingHits
	rec = postChat(`{"model":"custom-model","messages":[{"role":"user","content":"hello"}]}`)
	require.Equal(t, http.StatusPaymentRequired, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), "insufficient_quota")
	assert.Equal(t, failingBefore+1, failingHits)
	assert.Zero(t, platformHits, "a fallback without sufficient balance never reaches the platform")
	assert.Equal(t, beforeLogs+1, usageCount())
	entry = latestLog()
	assert.Equal(t, service.BillingSourceUserBalance, entry.BillingSource)
	assert.Equal(t, service.CallStatusError, entry.Status)
	assert.Equal(t, "insufficient_quota", entry.ErrorCode)
	assert.Zero(t, entry.ChargedMicros)
	assert.Equal(t, "platform-chat", entry.ModelName)
	assert.Equal(t, "custom-model", entry.RequestedModel)
	assert.Equal(t, 1, entry.RoutingAttempts)
	assert.Zero(t, balance())

	_, err = e.llm.AdjustUserBalance(e.platformAdmin, user.ID, service.MicrosPerCNY, "top-up", testMeta)
	require.NoError(t, err)

	beforeLogs = usageCount()
	failingBefore = failingHits
	platformBefore := platformHits
	rec = postChat(`{"model":"custom-model","messages":[{"role":"user","content":"hello"}]}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	response = chatResponse{}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &response))
	require.Len(t, response.Choices, 1)
	assert.Equal(t, "from platform", response.Choices[0].Message.Content)
	assert.Equal(t, failingBefore+1, failingHits)
	assert.Equal(t, platformBefore+1, platformHits)
	assert.Equal(t, "Bearer sk-platform-secret", platformAuth)
	assert.Equal(t, "platform-chat", platformModelName)
	assert.Equal(t, beforeLogs+1, usageCount())
	entry = latestLog()
	assert.Equal(t, service.BillingSourceUserBalance, entry.BillingSource)
	assert.Equal(t, platformModel.ID, entry.ModelID)
	assert.Equal(t, "platform-chat", entry.ModelName)
	assert.Equal(t, "custom-model", entry.RequestedModel)
	assert.Equal(t, platformChannel.ID, entry.ChannelID)
	assert.Equal(t, "Platform Upstream", entry.ChannelName)
	assert.Equal(t, 100, entry.PromptTokens)
	assert.Equal(t, 50, entry.CompletionTokens)
	assert.Equal(t, int64(2000), entry.CostMicros)
	assert.Equal(t, int64(2000), entry.ChargedMicros)
	assert.Equal(t, 2, entry.RoutingAttempts, "one BYOK attempt plus one platform attempt")
	assert.Equal(t, service.MicrosPerCNY-2000, balance())

	beforeLogs = usageCount()
	platformBefore = platformHits
	rec = postChat(`{"model":"custom-model","stream":true,"messages":[{"role":"user","content":"hello"}]}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Header().Get("Content-Type"), "text/event-stream")
	streamBody = rec.Body.String()
	assert.Contains(t, streamBody, "plat")
	assert.Contains(t, streamBody, "form")
	assert.Contains(t, streamBody, "[DONE]")
	assert.Equal(t, platformBefore+1, platformHits)
	assert.Equal(t, "platform-chat", platformModelName)
	assert.Equal(t, beforeLogs+1, usageCount())
	entry = latestLog()
	assert.Equal(t, service.BillingSourceUserBalance, entry.BillingSource)
	assert.True(t, entry.IsStream)
	assert.Equal(t, "platform-chat", entry.ModelName)
	assert.Equal(t, "custom-model", entry.RequestedModel)
	assert.Equal(t, int64(2000), entry.CostMicros)
	assert.Equal(t, int64(2000), entry.ChargedMicros)
	assert.Equal(t, 2, entry.RoutingAttempts)
	assert.Equal(t, service.MicrosPerCNY-4000, balance())

	// Disabling platform fallback makes a failed BYOK call fail on its own.
	_, err = e.llm.UpdateBYOKSettings(user, service.BYOKSettingsInput{FallbackToPlatform: boolPtr(false)}, testMeta)
	require.NoError(t, err)
	beforeLogs = usageCount()
	failingBefore = failingHits
	platformBefore = platformHits
	rec = postChat(`{"model":"custom-model","messages":[{"role":"user","content":"hello"}]}`)
	assert.Equal(t, http.StatusBadGateway, rec.Code, rec.Body.String())
	assert.Equal(t, failingBefore+1, failingHits)
	assert.Equal(t, platformBefore, platformHits, "disabled fallback never calls the platform")
	assert.Equal(t, beforeLogs+1, usageCount())
	entry = latestLog()
	assert.Equal(t, service.BillingSourceBYOK, entry.BillingSource)
	assert.Equal(t, service.CallStatusError, entry.Status)
	assert.Equal(t, "upstream_error", entry.ErrorCode)
	assert.Zero(t, entry.ChargedMicros)
	assert.Equal(t, "Failing Relay", entry.ChannelName)
	assert.Equal(t, 1, entry.RoutingAttempts)
	assert.Equal(t, service.MicrosPerCNY-4000, balance())

	// Re-enable fallback, then disable BYOK routing itself: requests skip the
	// relays entirely and run the original platform flow.
	_, err = e.llm.UpdateBYOKSettings(user, service.BYOKSettingsInput{
		Enabled: boolPtr(true), FallbackToPlatform: boolPtr(true),
	}, testMeta)
	require.NoError(t, err)
	_, err = e.llm.UpdateBYOKSettings(user, service.BYOKSettingsInput{Enabled: boolPtr(false)}, testMeta)
	require.NoError(t, err)
	beforeLogs = usageCount()
	failingBefore = failingHits
	platformBefore = platformHits
	rec = postChat(`{"model":"custom-model","messages":[{"role":"user","content":"hello"}]}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, failingBefore, failingHits, "disabled BYOK routing skips relays")
	assert.Equal(t, platformBefore+1, platformHits)
	assert.Equal(t, beforeLogs+1, usageCount())
	entry = latestLog()
	assert.Equal(t, service.BillingSourceUserBalance, entry.BillingSource)
	assert.Equal(t, "platform-chat", entry.ModelName)
	assert.Equal(t, "custom-model", entry.RequestedModel)
	assert.Equal(t, 1, entry.RoutingAttempts)
	assert.Equal(t, int64(2000), entry.ChargedMicros)
	assert.Equal(t, service.MicrosPerCNY-6000, balance())

	// With BYOK disabled and fallback disabled, the model is unavailable.
	_, err = e.llm.UpdateBYOKSettings(user, service.BYOKSettingsInput{FallbackToPlatform: boolPtr(false)}, testMeta)
	require.NoError(t, err)
	platformBefore = platformHits
	rec = postChat(`{"model":"custom-model","messages":[{"role":"user","content":"hello"}]}`)
	assert.Equal(t, http.StatusNotFound, rec.Code, rec.Body.String())
	assert.Equal(t, platformBefore, platformHits)
}

// The personal online trial honors the selected key's BYOK configuration for
// explicit BYOK models and for platform models shadowed by a BYOK model name.
// BYOK calls are logged at zero cost; platform fallback and org token exclusion
// keep the data-plane semantics.
func TestTrialChatUsesPersonalBYOK(t *testing.T) {
	e := setupEnv(t)
	user := e.register(t, "trial_byok")

	var byokHits int
	var byokModels []string
	byokUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		byokHits++
		var body struct {
			Model  string `json:"model"`
			Stream bool   `json:"stream"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		byokModels = append(byokModels, body.Model)
		if body.Stream {
			w.Header().Set("Content-Type", "text/event-stream")
			flusher, ok := w.(http.Flusher)
			if !ok {
				http.Error(w, "streaming unsupported", http.StatusInternalServerError)
				return
			}
			for _, line := range []string{
				`data: {"id":"chatcmpl-trial-byok-stream","object":"chat.completion.chunk","created":1,"model":"custom-model","choices":[{"index":0,"delta":{"role":"assistant","content":"stream-"}}]}`,
				``,
				`data: {"id":"chatcmpl-trial-byok-stream","object":"chat.completion.chunk","created":1,"model":"custom-model","choices":[{"index":0,"delta":{"content":"byok"},"finish_reason":"stop"}]}`,
				``,
				`data: {"id":"chatcmpl-trial-byok-stream","object":"chat.completion.chunk","created":1,"model":"custom-model","choices":[],"usage":{"prompt_tokens":6,"completion_tokens":2,"total_tokens":8}}`,
				``,
				`data: [DONE]`,
				``,
			} {
				_, _ = io.WriteString(w, line+"\n")
				flusher.Flush()
			}
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"chatcmpl-trial-byok","object":"chat.completion","created":1,"model":"custom-model","choices":[{"index":0,"message":{"role":"assistant","content":"from byok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":7,"completion_tokens":3,"total_tokens":10}}`)
	}))
	defer byokUpstream.Close()

	var platformHits int
	var platformModels []string
	platformUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		platformHits++
		var body struct {
			Model string `json:"model"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		platformModels = append(platformModels, body.Model)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"chatcmpl-trial-platform","object":"chat.completion","created":1,"model":"platform-chat","choices":[{"index":0,"message":{"role":"assistant","content":"from platform"},"finish_reason":"stop"}],"usage":{"prompt_tokens":100,"completion_tokens":50,"total_tokens":150}}`)
	}))
	defer platformUpstream.Close()

	platformChannel, err := e.llm.CreateChannel(e.platformAdmin, service.ChannelInput{
		Name: "Trial Platform Upstream", Provider: "openai", BaseURL: platformUpstream.URL + "/v1", APIKey: "sk-platform-trial", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	platformModel, err := e.llm.CreateModel(e.platformAdmin, service.ModelInput{
		Name: "platform-chat", DisplayName: "Platform Chat",
		InputPrice: 10, OutputPrice: 20, Currency: "CNY", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	linkModels(t, e, platformChannel, platformModel.ID)

	modelRow := func(name string) service.BYOKModelInput {
		return service.BYOKModelInput{
			Name: name, FallbackModelID: platformModel.ID,
			BillingMode: model.BillingModeToken, InputPrice: 10, OutputPrice: 20, Currency: "CNY",
		}
	}
	byokRoute, err := e.llm.CreateBYOKRoute(user, service.BYOKRouteInput{
		Name: "Trial Relay", Provider: "openai", BaseURL: byokUpstream.URL + "/v1",
		APIKey: "sk-byok-trial-secret",
		Models: []service.BYOKModelInput{modelRow("custom-model"), modelRow("platform-chat")},
	}, testMeta)
	require.NoError(t, err)
	_, err = e.llm.UpdateBYOKSettings(user, service.BYOKSettingsInput{
		Targets: []service.BYOKSettingTargetInput{{BYOKID: byokRoute.ID, Priority: 100, Weight: 100}},
	}, testMeta)
	require.NoError(t, err)

	tokenView, err := e.llm.CreateUserToken(user, service.TokenInput{Name: "Trial key"}, testMeta)
	require.NoError(t, err)

	org, err := e.admin.CreateOrganization(e.platformAdmin, "Trial BYOK Org", "", user.ID, testMeta)
	require.NoError(t, err)
	orgToken, err := e.llm.CreateToken(user, org.ID, service.TokenInput{Name: "Org trial key"}, testMeta)
	require.NoError(t, err)

	cfg := e.config
	cfg.EncryptionKey = []byte("test-secret")
	cfg.CSRFSecret = []byte("test-csrf-secret")
	cfg.ChatTimeout = 10 * time.Second
	cfg.ChatRPM = 30
	cfg.USDToCNYRate = 7.2
	handler := portalapi.New(cfg, e.db).Handler()
	rawSession, _, err := e.auth.CreateSession(user, testMeta)
	require.NoError(t, err)
	csrf := security.DeriveCSRF(cfg.CSRFSecret, rawSession)

	postTrial := func(path, payload string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-CSRF-Token", csrf)
		req.AddCookie(&http.Cookie{Name: "org_portal_session", Value: rawSession})
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
	personalTrial := func(payload string) *httptest.ResponseRecorder {
		return postTrial("/api/me/trial/chat", payload)
	}
	usageCount := func() int64 {
		var count int64
		require.NoError(t, e.db.Model(&model.UsageLog{}).Where("user_id = ?", user.ID).Count(&count).Error)
		return count
	}
	latestLog := func() model.UsageLog {
		var entry model.UsageLog
		require.NoError(t, e.db.Where("user_id = ?", user.ID).Order("id DESC").First(&entry).Error)
		return entry
	}
	balance := func() int64 {
		var row model.User
		require.NoError(t, e.db.First(&row, user.ID).Error)
		return row.BalanceMicros
	}
	var trialResponse struct {
		Data struct {
			Content string            `json:"content"`
			Model   string            `json:"model"`
			Usage   service.ChatUsage `json:"usage"`
		} `json:"data"`
	}

	beforeLogs := usageCount()
	rec := personalTrial(fmt.Sprintf(`{"token_id":%d,"model_name":"custom-model","messages":[{"role":"user","content":"hello"}]}`, tokenView.Token.ID))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &trialResponse))
	assert.Equal(t, "from byok", trialResponse.Data.Content)
	assert.Equal(t, "custom-model", trialResponse.Data.Model)
	assert.Equal(t, service.ChatUsage{PromptTokens: 7, CompletionTokens: 3, TotalTokens: 10}, trialResponse.Data.Usage)
	assert.Equal(t, 1, byokHits)
	assert.Equal(t, "custom-model", byokModels[0])
	assert.Zero(t, platformHits, "a BYOK trial call never touches the platform")
	assert.Equal(t, beforeLogs+1, usageCount())
	entry := latestLog()
	assert.Equal(t, service.BillingSourceBYOK, entry.BillingSource)
	assert.Equal(t, int64(130), entry.CostMicros)
	assert.Zero(t, entry.ChargedMicros)
	assert.Equal(t, "custom-model", entry.ModelName)
	assert.Equal(t, "custom-model", entry.RequestedModel)
	assert.Zero(t, entry.ChannelID)
	assert.Equal(t, "Trial Relay", entry.ChannelName)
	assert.Equal(t, "openai", entry.ChannelProvider)
	assert.Equal(t, 1, entry.RoutingAttempts)
	assert.Equal(t, service.CallStatusSuccess, entry.Status)
	assert.Zero(t, balance(), "BYOK trial calls need no platform balance")

	beforeLogs = usageCount()
	rec = personalTrial(fmt.Sprintf(`{"token_id":%d,"model_name":"custom-model","stream":true,"messages":[{"role":"user","content":"hello"}]}`, tokenView.Token.ID))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Header().Get("Content-Type"), "text/event-stream")
	streamBody := rec.Body.String()
	assert.Contains(t, streamBody, "stream-")
	assert.Contains(t, streamBody, "byok")
	assert.Contains(t, streamBody, "[DONE]")
	assert.Equal(t, 2, byokHits)
	assert.Zero(t, platformHits)
	assert.Equal(t, beforeLogs+1, usageCount())
	entry = latestLog()
	assert.Equal(t, service.BillingSourceBYOK, entry.BillingSource)
	assert.True(t, entry.IsStream)
	assert.Equal(t, int64(100), entry.CostMicros)
	assert.Zero(t, entry.ChargedMicros)
	assert.Equal(t, service.CallStatusSuccess, entry.Status)
	assert.Equal(t, 1, entry.RoutingAttempts)
	assert.Zero(t, balance())

	// Selecting the platform model through its catalog id still follows the
	// matching BYOK model name, matching the data-plane gateway semantics.
	beforeLogs = usageCount()
	rec = personalTrial(fmt.Sprintf(`{"token_id":%d,"model_id":%d,"messages":[{"role":"user","content":"hello"}]}`, tokenView.Token.ID, platformModel.ID))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	trialResponse = struct {
		Data struct {
			Content string            `json:"content"`
			Model   string            `json:"model"`
			Usage   service.ChatUsage `json:"usage"`
		} `json:"data"`
	}{}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &trialResponse))
	assert.Equal(t, "from byok", trialResponse.Data.Content)
	assert.Equal(t, 3, byokHits)
	assert.Equal(t, "platform-chat", byokModels[2])
	assert.Zero(t, platformHits)
	assert.Equal(t, beforeLogs+1, usageCount())
	entry = latestLog()
	assert.Equal(t, service.BillingSourceBYOK, entry.BillingSource)
	assert.Equal(t, "platform-chat", entry.ModelName)
	assert.Equal(t, "platform-chat", entry.RequestedModel)
	assert.Equal(t, int64(130), entry.CostMicros)
	assert.Zero(t, entry.ChargedMicros)

	// Organization tokens never participate in personal BYOK routing.
	beforeLogs = usageCount()
	rec = postTrial(fmt.Sprintf("/api/orgs/%d/me/trial/chat", org.ID), fmt.Sprintf(`{"token_id":%d,"model_name":"custom-model","messages":[{"role":"user","content":"hello"}]}`, orgToken.Token.ID))
	assert.Equal(t, http.StatusNotFound, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), "model_not_found")
	assert.Equal(t, 3, byokHits)
	assert.Zero(t, platformHits)
	assert.Zero(t, balance())

	// Disabling the only relay triggers the mapped platform fallback. Without
	// balance the fallback is refused before any platform call.
	_, err = e.llm.SetBYOKRouteEnabled(user, byokRoute.ID, false, testMeta)
	require.NoError(t, err)
	beforeLogs = usageCount()
	rec = personalTrial(fmt.Sprintf(`{"token_id":%d,"model_name":"custom-model","messages":[{"role":"user","content":"hello"}]}`, tokenView.Token.ID))
	assert.Equal(t, http.StatusPaymentRequired, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), "insufficient_quota")
	assert.Equal(t, 3, byokHits)
	assert.Zero(t, platformHits)
	assert.Equal(t, beforeLogs+1, usageCount())
	entry = latestLog()
	assert.Equal(t, service.BillingSourceUserBalance, entry.BillingSource)
	assert.Equal(t, service.CallStatusError, entry.Status)
	assert.Equal(t, "insufficient_quota", entry.ErrorCode)
	assert.Zero(t, balance())

	_, err = e.llm.AdjustUserBalance(e.platformAdmin, user.ID, service.MicrosPerCNY, "top-up", testMeta)
	require.NoError(t, err)
	beforeLogs = usageCount()
	rec = personalTrial(fmt.Sprintf(`{"token_id":%d,"model_name":"custom-model","messages":[{"role":"user","content":"hello"}]}`, tokenView.Token.ID))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	trialResponse = struct {
		Data struct {
			Content string            `json:"content"`
			Model   string            `json:"model"`
			Usage   service.ChatUsage `json:"usage"`
		} `json:"data"`
	}{}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &trialResponse))
	assert.Equal(t, "from platform", trialResponse.Data.Content)
	assert.Equal(t, 1, platformHits)
	assert.Equal(t, "platform-chat", platformModels[0])
	assert.Equal(t, beforeLogs+1, usageCount())
	entry = latestLog()
	assert.Equal(t, service.BillingSourceUserBalance, entry.BillingSource)
	assert.Equal(t, "platform-chat", entry.ModelName)
	assert.Equal(t, "custom-model", entry.RequestedModel)
	assert.Equal(t, int64(2000), entry.ChargedMicros)
	assert.Equal(t, service.MicrosPerCNY-2000, balance())

	boolPtr := func(value bool) *bool { return &value }
	_, err = e.llm.UpdateBYOKSettings(user, service.BYOKSettingsInput{FallbackToPlatform: boolPtr(false)}, testMeta)
	require.NoError(t, err)
	rec = personalTrial(fmt.Sprintf(`{"token_id":%d,"model_name":"custom-model","messages":[{"role":"user","content":"hello"}]}`, tokenView.Token.ID))
	assert.Equal(t, http.StatusNotFound, rec.Code, rec.Body.String())
	assert.Equal(t, 1, platformHits, "disabled fallback never calls the platform")
	assert.Equal(t, 3, byokHits)
	assert.Equal(t, service.MicrosPerCNY-2000, balance())

	// Duration billing uses the call latency when a chat response has no
	// measured duration. The priced cost is logged while the platform balance
	// stays untouched.
	token, err := e.llm.ResolveToken(tokenView.Key)
	require.NoError(t, err)
	durationPlan, err := e.llm.CheckBYOKCall(token, 0)
	require.NoError(t, err)
	durationItem := &model.Model{
		Name: "custom-model", DisplayName: "custom-model", Type: model.ModelTypeText,
		Scope: model.ResourceScopeUser, OwnerUserID: user.ID,
	}
	durationModel := &model.BYOKModel{
		BillingMode: model.BillingModeDuration, UnitPrice: 0.5, Currency: "CNY",
	}
	beforeBalance := balance()
	require.NoError(t, e.llm.SettleBYOK(token, durationPlan, durationItem, durationModel, service.ChatUsage{
		PromptTokens: 100, CompletionTokens: 50,
	}, service.CallTrace{RequestedModel: "custom-model", LatencyMillis: 2400, HTTPStatus: http.StatusOK}))
	entry = latestLog()
	assert.Equal(t, service.BillingSourceBYOK, entry.BillingSource)
	assert.Equal(t, int64(1_200_000), entry.CostMicros)
	assert.Zero(t, entry.ChargedMicros)
	assert.Equal(t, int64(2400), entry.DurationMillis)
	assert.Equal(t, beforeBalance, balance())
}

// BYOK model RPM/TPM limits apply only to BYOK-served calls. Successful BYOK
// calls do not consume platform traffic control, and an exhausted BYOK limit
// skips to the platform fallback where platform billing and traffic limits run.
func TestBYOKModelLimitsAreIsolatedFromPlatformTraffic(t *testing.T) {
	e := setupEnv(t)
	user := e.register(t, "byok_limits")
	second := e.register(t, "byok_tpm_limits")

	var byokHits int
	byokServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		byokHits++
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"chatcmpl-byok","object":"chat.completion","created":1,"model":"custom-model","choices":[{"index":0,"message":{"role":"assistant","content":"from byok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":7,"completion_tokens":50,"total_tokens":57}}`)
	}))
	defer byokServer.Close()

	var platformHits int
	platformServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		platformHits++
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"chatcmpl-platform","object":"chat.completion","created":1,"model":"platform-chat","choices":[{"index":0,"message":{"role":"assistant","content":"from platform"},"finish_reason":"stop"}],"usage":{"prompt_tokens":100,"completion_tokens":50,"total_tokens":150}}`)
	}))
	defer platformServer.Close()

	platformChannel, err := e.llm.CreateChannel(e.platformAdmin, service.ChannelInput{
		Name: "Platform Upstream", Provider: "openai", BaseURL: platformServer.URL + "/v1", APIKey: "sk-platform-secret", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	platformModel, err := e.llm.CreateModel(e.platformAdmin, service.ModelInput{
		Name: "platform-chat", DisplayName: "Platform Chat",
		InputPrice: 10, OutputPrice: 20, Currency: "CNY", Status: "active",
	}, testMeta)
	require.NoError(t, err)
	linkModels(t, e, platformChannel, platformModel.ID)

	_, err = e.llm.AdjustUserBalance(e.platformAdmin, user.ID, service.MicrosPerCNY, "top-up", testMeta)
	require.NoError(t, err)
	_, err = e.llm.SetUserTraffic(e.platformAdmin, user.ID, 1, service.MaxTrafficTPM, testMeta)
	require.NoError(t, err)

	rpmRoute, err := e.llm.CreateBYOKRoute(user, service.BYOKRouteInput{
		Name: "RPM Relay", Provider: "openai", BaseURL: byokServer.URL + "/v1",
		APIKey: "sk-byok-rpm-secret",
		Models: []service.BYOKModelInput{{
			Name: "custom-model", FallbackModelID: platformModel.ID, RPM: 1,
			BillingMode: model.BillingModeToken, InputPrice: 10, OutputPrice: 2, Currency: "CNY",
		}},
	}, testMeta)
	require.NoError(t, err)
	_, err = e.llm.UpdateBYOKSettings(user, service.BYOKSettingsInput{
		Targets: []service.BYOKSettingTargetInput{{BYOKID: rpmRoute.ID, Priority: 100, Weight: 100}},
	}, testMeta)
	require.NoError(t, err)

	tokenView, err := e.llm.CreateUserToken(user, service.TokenInput{Name: "BYOK limits"}, testMeta)
	require.NoError(t, err)

	cfg := e.config
	cfg.EncryptionKey = []byte("test-secret")
	cfg.CSRFSecret = []byte("test-csrf-secret")
	cfg.ChatTimeout = 10 * time.Second
	cfg.ChatRPM = 30
	cfg.USDToCNYRate = 7.2
	handler := portalapi.New(cfg, e.db).Handler()

	postChat := func(key, payload string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/chat/completions", strings.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+key)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
	latestLog := func(userID int64) model.UsageLog {
		var entry model.UsageLog
		require.NoError(t, e.db.Where("user_id = ?", userID).Order("id DESC").First(&entry).Error)
		return entry
	}
	balance := func(userID int64) int64 {
		var row model.User
		require.NoError(t, e.db.First(&row, userID).Error)
		return row.BalanceMicros
	}

	// First call is served by BYOK and must not consume the user's platform
	// RPM budget (set to 1).
	rec := postChat(tokenView.Key, `{"model":"custom-model","messages":[{"role":"user","content":"hello"}]}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), "from byok")
	assert.Equal(t, 1, byokHits)
	assert.Zero(t, platformHits)
	assert.Equal(t, service.MicrosPerCNY, balance(user.ID))
	entry := latestLog(user.ID)
	assert.Equal(t, service.BillingSourceBYOK, entry.BillingSource)
	assert.Equal(t, int64(170), entry.CostMicros)
	assert.Zero(t, entry.ChargedMicros)

	// Second call skips the relay because its BYOK RPM limit is exhausted and
	// falls back to the platform. The platform RPM budget is still available
	// and is consumed by this call.
	rec = postChat(tokenView.Key, `{"model":"custom-model","messages":[{"role":"user","content":"hello"}]}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), "from platform")
	assert.Equal(t, 1, byokHits, "rate-limited BYOK relay is skipped without an upstream attempt")
	assert.Equal(t, 1, platformHits)
	entry = latestLog(user.ID)
	assert.Equal(t, service.BillingSourceUserBalance, entry.BillingSource)
	assert.Equal(t, "platform-chat", entry.ModelName)
	assert.Equal(t, "custom-model", entry.RequestedModel)
	assert.Equal(t, int64(2000), entry.CostMicros)
	assert.Equal(t, int64(2000), entry.ChargedMicros)
	assert.Equal(t, service.MicrosPerCNY-2000, balance(user.ID))

	// Third call again skips BYOK, and the platform RPM limit now blocks the
	// fallback: platform traffic control is enforced on the fallback path.
	rec = postChat(tokenView.Key, `{"model":"custom-model","messages":[{"role":"user","content":"hello"}]}`)
	require.Equal(t, http.StatusTooManyRequests, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), "user_rate_limited")
	assert.Equal(t, 1, byokHits)
	assert.Equal(t, 1, platformHits, "blocked fallback never reaches the platform")
	assert.Equal(t, service.MicrosPerCNY-2000, balance(user.ID))
	entry = latestLog(user.ID)
	assert.Equal(t, service.CallStatusError, entry.Status)
	assert.Equal(t, "user_rate_limited", entry.ErrorCode)

	// TPM limit: the first call reserves prompt tokens and settlement adds the
	// measured completion tokens, so the next prompt is denied and falls back.
	_, err = e.llm.AdjustUserBalance(e.platformAdmin, second.ID, service.MicrosPerCNY, "top-up", testMeta)
	require.NoError(t, err)
	tpmRoute, err := e.llm.CreateBYOKRoute(second, service.BYOKRouteInput{
		Name: "TPM Relay", Provider: "openai", BaseURL: byokServer.URL + "/v1",
		APIKey: "sk-byok-tpm-secret",
		Models: []service.BYOKModelInput{{
			Name: "tpm-model", FallbackModelID: platformModel.ID, TPM: 50,
		}},
	}, testMeta)
	require.NoError(t, err)
	_, err = e.llm.UpdateBYOKSettings(second, service.BYOKSettingsInput{
		Targets: []service.BYOKSettingTargetInput{{BYOKID: tpmRoute.ID, Priority: 100, Weight: 100}},
	}, testMeta)
	require.NoError(t, err)
	secondToken, err := e.llm.CreateUserToken(second, service.TokenInput{Name: "BYOK TPM"}, testMeta)
	require.NoError(t, err)

	byokBefore := byokHits
	platformBefore := platformHits
	rec = postChat(secondToken.Key, `{"model":"tpm-model","messages":[{"role":"user","content":"hello"}]}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), "from byok")
	assert.Equal(t, byokBefore+1, byokHits)
	assert.Equal(t, platformBefore, platformHits)
	entry = latestLog(second.ID)
	assert.Equal(t, service.BillingSourceBYOK, entry.BillingSource)
	assert.Equal(t, 7, entry.PromptTokens)
	assert.Equal(t, 50, entry.CompletionTokens)

	rec = postChat(secondToken.Key, `{"model":"tpm-model","messages":[{"role":"user","content":"hello"}]}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), "from platform")
	assert.Equal(t, byokBefore+1, byokHits, "settled completion tokens exhausted the BYOK TPM limit")
	assert.Equal(t, platformBefore+1, platformHits)
	entry = latestLog(second.ID)
	assert.Equal(t, service.BillingSourceUserBalance, entry.BillingSource)
	assert.Equal(t, "platform-chat", entry.ModelName)
	assert.Equal(t, "tpm-model", entry.RequestedModel)
	assert.Equal(t, int64(2000), entry.ChargedMicros)
	assert.Equal(t, service.MicrosPerCNY-2000, balance(second.ID))
}

func TestMigrateRemovesRetiredSchema(t *testing.T) {
	e := setupEnv(t)
	user := e.register(t, "retiredschema")
	tokenView, err := e.llm.CreateUserToken(user, service.TokenInput{Name: "Legacy trial"}, testMeta)
	require.NoError(t, err)

	legacyStatements := []string{
		`ALTER TABLE api_tokens ADD COLUMN trial boolean NOT NULL DEFAULT FALSE`,
		`ALTER TABLE api_tokens ADD COLUMN routing_strategy varchar(16) NOT NULL DEFAULT ''`,
		`ALTER TABLE channels ADD COLUMN trial_enabled boolean NOT NULL DEFAULT FALSE`,
		`ALTER TABLE channels ADD COLUMN trial_rpm integer NOT NULL DEFAULT 0`,
		`ALTER TABLE channels ADD COLUMN priority integer NOT NULL DEFAULT 0`,
		`ALTER TABLE channels ADD COLUMN weight integer NOT NULL DEFAULT 0`,
		`ALTER TABLE channels ADD COLUMN purchase_discount double precision NOT NULL DEFAULT 1`,
		`ALTER TABLE channels ADD COLUMN sale_multiplier double precision NOT NULL DEFAULT 1`,
		`ALTER TABLE models ADD COLUMN visibility varchar(16) NOT NULL DEFAULT ''`,
		`ALTER TABLE models ADD COLUMN trial_enabled boolean NOT NULL DEFAULT FALSE`,
		`ALTER TABLE users ADD COLUMN mfa_enabled boolean NOT NULL DEFAULT FALSE`,
		`ALTER TABLE users ADD COLUMN mfa_secret text NOT NULL DEFAULT ''`,
		`ALTER TABLE users ADD COLUMN mfa_recovery_hashes text NOT NULL DEFAULT ''`,
		`ALTER TABLE users ADD COLUMN mfa_last_used_step bigint NOT NULL DEFAULT 0`,
		`ALTER TABLE announcements ADD COLUMN category varchar(16) NOT NULL DEFAULT ''`,
		`ALTER TABLE announcements ADD COLUMN starts_at timestamptz`,
		`ALTER TABLE announcements ADD COLUMN expires_at timestamptz`,
		`ALTER TABLE announcements ADD COLUMN pinned_until timestamptz`,
		`ALTER TABLE audit_logs ADD COLUMN target_type varchar(32) NOT NULL DEFAULT ''`,
		`ALTER TABLE audit_logs ADD COLUMN target_id varchar(64) NOT NULL DEFAULT ''`,
		`ALTER TABLE audit_logs ADD COLUMN module varchar(32) NOT NULL DEFAULT ''`,
		`CREATE TABLE mfa_challenges (id bigint PRIMARY KEY)`,
		`CREATE TABLE byok_mappings (
			id bigint PRIMARY KEY, user_id bigint NOT NULL, model_name varchar(128) NOT NULL,
			model_key varchar(128) NOT NULL, fallback_model_id bigint NOT NULL,
			created_at timestamptz, updated_at timestamptz)`,
		`CREATE TABLE quota_allocations (
			id bigint PRIMARY KEY, organization_id bigint NOT NULL, unit_id bigint, user_id bigint,
			amount_micros bigint NOT NULL DEFAULT 0, used_micros bigint NOT NULL DEFAULT 0,
			status varchar(16) NOT NULL DEFAULT 'active', note varchar(200), created_by bigint NOT NULL,
			created_at timestamptz, updated_at timestamptz)`,
	}
	for _, statement := range legacyStatements {
		require.NoError(t, e.db.Exec(statement).Error)
	}
	require.NoError(t, e.db.Exec(`UPDATE api_tokens SET trial = TRUE, routing_strategy = 'priority' WHERE id = ?`, tokenView.Token.ID).Error)
	require.NoError(t, e.db.Exec(`INSERT INTO system_settings (key, value, updated_at)
		VALUES ('default_model_routing_strategy', 'priority', NOW())`).Error)

	require.NoError(t, db.Migrate(e.db))
	require.NoError(t, db.Migrate(e.db), "migration must be idempotent")

	for _, table := range []string{"mfa_challenges", "byok_mappings", "quota_allocations"} {
		var count int64
		require.NoError(t, e.db.Raw(`SELECT COUNT(*) FROM information_schema.tables
			WHERE table_schema = current_schema() AND table_name = ?`, table).Scan(&count).Error)
		assert.Zero(t, count, "retired table %s must be dropped", table)
	}
	for _, column := range [][2]string{
		{"api_tokens", "trial"}, {"api_tokens", "routing_strategy"},
		{"channels", "trial_enabled"}, {"channels", "trial_rpm"}, {"channels", "priority"},
		{"channels", "weight"}, {"channels", "purchase_discount"}, {"channels", "sale_multiplier"},
		{"models", "visibility"}, {"models", "trial_enabled"},
		{"users", "mfa_enabled"}, {"users", "mfa_secret"},
		{"users", "mfa_recovery_hashes"}, {"users", "mfa_last_used_step"},
		{"announcements", "category"}, {"announcements", "starts_at"},
		{"announcements", "expires_at"}, {"announcements", "pinned_until"},
		{"audit_logs", "target_type"}, {"audit_logs", "target_id"}, {"audit_logs", "module"},
	} {
		var count int64
		require.NoError(t, e.db.Raw(`SELECT COUNT(*) FROM information_schema.columns
			WHERE table_schema = current_schema() AND table_name = ? AND column_name = ?`,
			column[0], column[1]).Scan(&count).Error)
		assert.Zero(t, count, "retired column %s.%s must be dropped", column[0], column[1])
	}

	var retiredSetting int64
	require.NoError(t, e.db.Raw(`SELECT COUNT(*) FROM system_settings
		WHERE key = 'default_model_routing_strategy'`).Scan(&retiredSetting).Error)
	assert.Zero(t, retiredSetting, "retired routing setting row must be removed")

	var stored model.APIToken
	require.NoError(t, e.db.First(&stored, tokenView.Token.ID).Error)
	assert.Equal(t, model.TokenStatusRevoked, stored.Status, "legacy trial tokens stay unusable")
	_, err = e.llm.ResolveToken(tokenView.Key)
	require.Error(t, err)
}
