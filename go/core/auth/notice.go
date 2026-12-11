package auth

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/module"
)

var securityNotices = map[string][2]module.I18n{
	"security.password_changed": {
		{"vi": "Mật khẩu của bạn đã được thay đổi", "en": "Your password was changed"},
		{"vi": "Mật khẩu tài khoản của bạn vừa được thay đổi. Nếu không phải bạn, hãy liên hệ quản trị viên ngay.", "en": "Your account password was just changed. If this was not you, contact an administrator immediately."}},
	"security.mfa_changed": {
		{"vi": "Xác thực đa yếu tố đã thay đổi", "en": "Your MFA settings changed"},
		{"vi": "Phương thức MFA của tài khoản vừa được thêm, xoá hoặc đặt lại. Nếu không phải bạn, hãy liên hệ quản trị viên ngay.", "en": "An MFA method on your account was added, removed or reset. If this was not you, contact an administrator immediately."}},
	"security.email_changed": {
		{"vi": "Email của bạn đã được thay đổi", "en": "Your email was changed"},
		{"vi": "Email đăng nhập của tài khoản vừa được thay đổi. Nếu không phải bạn, hãy liên hệ quản trị viên ngay.", "en": "Your account email was just changed. If this was not you, contact an administrator immediately."}},
	"security.api_token_created": {
		{"vi": "Đã tạo API token mới", "en": "A new API token was created"},
		{"vi": "Một API token mới vừa được tạo cho tài khoản của bạn. Nếu không phải bạn, hãy thu hồi token ngay.", "en": "A new API token was created for your account. If this was not you, revoke it immediately."}},
	"security.api_token_revoked": {
		{"vi": "Đã thu hồi API token", "en": "An API token was revoked"},
		{"vi": "Một API token của tài khoản bạn vừa bị thu hồi.", "en": "An API token of your account was revoked."}},
}

// SecurityNotice (NTF-02) tells the user about a security-relevant change on their own account. The in-app
// notification is always written; the notifier only queues an email when SMTP is configured. tx is the caller's
// transaction so the notice commits or rolls back with the change.
func (s *Service) SecurityNotice(ctx context.Context, tx pgx.Tx, userID uuid.UUID, code string) error {
	if s.Notify == nil {
		return nil
	}
	t, ok := securityNotices[code]
	if !ok {
		return nil
	}
	return s.Notify.Send(ctx, tx, module.Notification{UserID: userID, Type: code, Title: t[0], Body: t[1], Link: "/settings"})
}
