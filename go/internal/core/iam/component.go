// Package iam implements Identity & Access Management: user lifecycle, invitations,
// lock/disable with ownership transfer, groups, service accounts, and UserReader (IAM-01..11).
package iam

import (
	"context"

	"github.com/hieunyit/webkit/go/internal/core/auth"
	"github.com/hieunyit/webkit/go/internal/platform/keys"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
)

// Module is the core IAM component. Register with App.UseCore(iam.Component()).
type Module struct {
	module.Base
	svc        *Service
	authOps    AuthOps
	features   func(string) bool
	breakGlass []string
}

func Component() *Module { return &Module{svc: NewService(nil, nil, nil)} }

func (m *Module) Name() string { return "iam" }
func (m *Module) IsCore()      {}

// Service returns the underlying IAM service (valid immediately, initialized after Init).
func (m *Module) Service() *Service { return m.svc }

// SetAuth injects a custom AuthOps (e.g. iam.NewAuthServiceAdapter(authComp.Service()) or test double).
func (m *Module) SetAuth(a AuthOps) *Module {
	m.authOps = a
	if m.svc != nil {
		m.svc.AuthOps = a
	}
	return m
}

// SetAuthService wires A2's *auth.Service and registers IAM's ServiceAccountActive callback on it.
func (m *Module) SetAuthService(s *auth.Service) *Module {
	if s == nil {
		return m
	}
	s.ServiceAccountActive = m.svc.IsServiceAccountActive
	return m.SetAuth(NewAuthServiceAdapter(s))
}

// SetFeatureChecker optionally wires config.Config.Feature for feature flags (e.g. service_accounts).
func (m *Module) SetFeatureChecker(fn func(string) bool) *Module {
	m.features = fn
	if m.svc != nil {
		m.svc.Features = fn
	}
	return m
}

// SetBreakGlassUsers configures emails exempt from IAM-11 inactive auto-lock.
func (m *Module) SetBreakGlassUsers(emails []string) *Module {
	m.breakGlass = emails
	if m.svc != nil {
		m.svc.BreakGlass = emails
	}
	return m
}

func (m *Module) Permissions() []module.Permission {
	return []module.Permission{
		{
			Code:        "user:manage",
			Description: module.I18n{"vi": "Quản lý người dùng", "en": "Manage users"},
			GlobalOnly:  true,
		},
		{
			Code:        "group:manage",
			Description: module.I18n{"vi": "Quản lý nhóm người dùng", "en": "Manage user groups"},
			GlobalOnly:  true,
		},
	}
}

func (m *Module) AuditActions() []module.AuditAction {
	actions := []struct{ code, vi, en string }{
		{"user.invited", "Mời người dùng", "User invited"},
		{"user.updated", "Cập nhật người dùng", "User updated"},
		{"user.invitation_resent", "Gửi lại lời mời", "Invitation resent"},
		{"user.invitation_revoked", "Thu hồi lời mời", "Invitation revoked"},
		{"user.locked", "Khoá người dùng", "User locked"},
		{"user.unlocked", "Mở khoá người dùng", "User unlocked"},
		{"user.disabled", "Vô hiệu hoá người dùng", "User disabled"},
		{"user.enabled", "Kích hoạt lại người dùng", "User enabled"},
		{"user.mfa_reset", "Đặt lại MFA người dùng", "User MFA reset"},
		{"user.password_reset_sent", "Gửi đặt lại mật khẩu", "Password reset sent"},
		{"user.sessions_revoked", "Huỷ toàn bộ phiên người dùng", "User sessions revoked"},
		{"user.ownership_transferred", "Chuyển giao quyền sở hữu", "Ownership transferred"},
		{"user.api_token_revoked", "Thu hồi API token của người dùng", "User API token revoked"},
		{"group.created", "Tạo nhóm", "Group created"},
		{"group.updated", "Cập nhật nhóm", "Group updated"},
		{"group.deleted", "Xoá nhóm", "Group deleted"},
		{"group.member_added", "Thêm thành viên nhóm", "Group member added"},
		{"group.member_updated", "Cập nhật thành viên nhóm", "Group member updated"},
		{"group.member_removed", "Xoá thành viên nhóm", "Group member removed"},
		{"service_account.created", "Tạo service account", "Service account created"},
		{"service_account.updated", "Cập nhật service account", "Service account updated"},
		{"service_account.disabled", "Vô hiệu hoá service account", "Service account disabled"},
		{"service_account.enabled", "Kích hoạt lại service account", "Service account enabled"},
		{"service_account.token_created", "Tạo token service account", "Service account token created"},
		{"service_account.token_revoked", "Thu hồi token service account", "Service account token revoked"},
	}
	out := make([]module.AuditAction, 0, len(actions))
	for _, a := range actions {
		out = append(out, module.AuditAction{Code: a.code, Label: module.I18n{"vi": a.vi, "en": a.en}})
	}
	return out
}

// Extensions declares the IAM-11 unused-token notification (in-app and email by default).
func (m *Module) Extensions() module.Extensions {
	return module.Extensions{Notifications: []module.NotificationType{{Code: NotifUnusedTokens,
		Label: module.I18n{"vi": "API token lâu không dùng", "en": "Unused API tokens"}, DefaultChannels: []string{"in_app", "email"}}}}
}

func (m *Module) Settings() []module.SettingDef {
	return []module.SettingDef{
		{
			Key:   "policies.inactive_lock_days",
			Label: module.I18n{"vi": "Số ngày không đăng nhập tự khoá", "en": "Inactive auto-lock days"},
			// COR-Q2: 0 (off) or at least minInactiveLockDays, so the 7-day warning always comes first.
			Schema:  []byte(`{"type":"integer","maximum":3650,"anyOf":[{"minimum":8},{"enum":[0]}]}`),
			Default: []byte(`90`),
		},
	}
}

func (m *Module) Jobs() []module.JobHandler {
	return []module.JobHandler{
		{
			Name:     "iam.scheduled_disable",
			Schedule: "*/15 * * * *",
			Handle: func(ctx context.Context, _ module.Job) error {
				return m.svc.runScheduledDisable(ctx)
			},
		},
		{
			Name:     "iam.unused_tokens", // IAM-11: tokens idle past policies.unused_token_days -> owners + super admins
			Schedule: "30 2 * * *",
			Handle: func(ctx context.Context, _ module.Job) error {
				return m.svc.RunUnusedTokenReport(ctx)
			},
		},
		// P5: a plugin's OwnershipProvider runs on the plugin pool (never gated: a data obligation).
		{Name: JobTransferPlugin, Handle: m.svc.transferPlugin, Obligation: true},
		{
			Name:     "iam.inactive_lock",
			Schedule: "0 2 * * *",
			Handle: func(ctx context.Context, _ module.Job) error {
				return m.svc.runInactiveLock(ctx)
			},
		},
	}
}

func (m *Module) Provide(d *module.Deps) error {
	if m.svc == nil {
		m.svc = NewService(d.DB, d.Tx, d.Log)
	} else {
		m.svc.DB, m.svc.Tx = d.DB, d.Tx
	}
	d.Users = m.svc
	return nil
}

func (m *Module) SetRegistry(r module.Registry) error {
	m.svc.setRegistry(r)
	return nil
}

func (m *Module) Init(_ context.Context, d module.Deps) error {
	m.svc.DB = d.DB
	m.svc.Tx = d.Tx
	m.svc.Authz = d.Authz
	m.svc.Audit = d.Audit
	m.svc.Events = d.Events
	m.svc.Jobs = d.Jobs
	m.svc.Notify = d.Notify
	m.svc.Settings = d.Settings
	if d.Log != nil {
		m.svc.Log = d.Log
	}
	if d.Clock != nil {
		m.svc.Clock = d.Clock
	}
	if m.authOps != nil {
		m.svc.AuthOps = m.authOps
	}
	if m.features != nil {
		m.svc.Features = m.features
	} else if root := config.RootOf(d.Config); root.Loaded() { // features.* straight from webkit.yaml when no checker was injected
		m.svc.Features = root.Feature
	}
	if root := config.RootOf(d.Config); root.Loaded() {
		m.svc.SATokenMaxDays = root.Policies.SATokenMaxDays
		m.svc.UnusedTokenDays = root.Policies.UnusedTokenDays
	}
	if len(m.breakGlass) > 0 {
		m.svc.BreakGlass = m.breakGlass
	}
	if k := keys.PageToken(); k != "" { // keys.page_token (B7-P)
		m.svc.PageKey = []byte("iam:" + k)
	}
	return nil
}

func (m *Module) Routes(r module.Router) {
	pub := module.Authenticated()
	reqUser := module.Require("user:manage")
	reqGroup := module.Require("group:manage")

	// Users (8.3)
	r.GET("/users", requireAuth(m.svc.handleListUsers), pub)
	r.POST("/users", m.svc.handleInviteUser, reqUser)
	r.POST("/users:batchInvite", m.svc.handleBatchInviteUsers, reqUser)
	r.Batch("/users:batchDisable", m.svc.handleBatchDisableUsers, reqUser)
	r.Batch("/users:batchEnable", m.svc.handleBatchEnableUsers, reqUser)
	r.Batch("/users:batchResendInvitation", m.svc.handleBatchResendInvitation, reqUser)
	// Spec 8.3: user:manage or the user themself (handler decides).
	r.GET("/users/{user_id}", requireAuth(m.svc.handleGetUser), pub)
	r.PATCH("/users/{user_id}", m.svc.handlePatchUser, reqUser, module.MergePatch())
	r.POST("/users/{user_id}:resendInvitation", m.svc.handleResendInvitation, reqUser)
	r.POST("/users/{user_id}:revokeInvitation", m.svc.handleRevokeInvitation, reqUser)
	r.POST("/users/{user_id}:lock", m.svc.handleLockUser, reqUser)
	r.POST("/users/{user_id}:unlock", m.svc.handleUnlockUser, reqUser)
	r.POST("/users/{user_id}:disable", m.svc.handleDisableUser, reqUser)
	r.POST("/users/{user_id}:enable", m.svc.handleEnableUser, reqUser)
	r.POST("/users/{user_id}:resetMfa", m.svc.handleResetMFA, reqUser)
	r.POST("/users/{user_id}:sendPasswordReset", m.svc.handleSendPasswordReset, reqUser)
	r.GET("/users/{user_id}/effective-permissions", m.svc.handleEffectivePermissions, reqUser)
	r.GET("/users/{user_id}/sessions", m.svc.handleUserSessions, reqUser)
	r.POST("/users/{user_id}/sessions:revokeAll", m.svc.handleRevokeAllUserSessions, reqUser)
	r.GET("/users/{user_id}/ownerships", m.svc.handleUserOwnerships, reqUser)
	r.GET("/users/{user_id}/api-tokens", m.svc.handleListUserAPITokens, reqUser)
	r.DELETE("/users/{user_id}/api-tokens/{token_id}", m.svc.handleRevokeUserAPIToken, reqUser)
	r.GET("/unused-api-tokens", m.svc.handleListUnusedTokens, reqUser) // IAM-11

	// Groups (8.4)
	r.GET("/groups", requireAuth(m.svc.handleListGroups), pub)
	r.POST("/groups", m.svc.handleCreateGroup, reqGroup)
	r.GET("/groups/{group_id}", requireAuth(m.svc.handleGetGroup), pub)
	r.PATCH("/groups/{group_id}", m.svc.handlePatchGroup, reqGroup, module.MergePatch())
	r.DELETE("/groups/{group_id}", m.svc.handleDeleteGroup, reqGroup)
	// group:manage, or member:manage at the scopes the group is bound to (handler decides): any of the two at any scope.
	r.GET("/groups/{group_id}/members", requireAuth(m.svc.handleListGroupMembers), module.Require("group:manage", "member:manage"), module.AnyScope(module.AnyScopeAll))
	r.POST("/groups/{group_id}/members", m.svc.handleAddGroupMember, reqGroup)
	r.Batch("/groups/{group_id}/members:batchAdd", m.svc.handleBatchAddGroupMembers, reqGroup)
	r.Batch("/groups/{group_id}/members:batchRemove", m.svc.handleBatchRemoveGroupMembers, reqGroup)
	r.PATCH("/groups/{group_id}/members/{user_id}", m.svc.handlePatchGroupMember, reqGroup, module.MergePatch())
	r.DELETE("/groups/{group_id}/members/{user_id}", m.svc.handleRemoveGroupMember, reqGroup)

	// Service accounts (8.5): member:manage at any scope at the router; handlers apply IAM-08 per binding scope.
	anyMember := []module.RouteOption{module.Require("member:manage"), module.AnyScope(module.AnyScopeAll)}
	r.GET("/service-accounts", requireAuth(m.svc.handleListServiceAccounts), anyMember...)
	r.POST("/service-accounts", requireAuth(m.svc.handleCreateServiceAccount), anyMember...)
	r.GET("/service-accounts/{service_account_id}", requireAuth(m.svc.handleGetServiceAccount), anyMember...)
	r.PATCH("/service-accounts/{service_account_id}", requireAuth(m.svc.handlePatchServiceAccount), append(anyMember, module.MergePatch())...)
	r.POST("/service-accounts/{service_account_id}:disable", requireAuth(m.svc.handleDisableServiceAccount), anyMember...)
	r.POST("/service-accounts/{service_account_id}:enable", requireAuth(m.svc.handleEnableServiceAccount), anyMember...)
	r.GET("/service-accounts/{service_account_id}/tokens", requireAuth(m.svc.handleListServiceAccountTokens), anyMember...)
	r.POST("/service-accounts/{service_account_id}/tokens", requireAuth(m.svc.handleCreateServiceAccountToken), module.Require("member:manage"), module.AnyScope(module.AnyScopeAll), module.NoReplayStore())
	r.DELETE("/service-accounts/{service_account_id}/tokens/{token_id}", requireAuth(m.svc.handleRevokeServiceAccountToken), anyMember...)
}
