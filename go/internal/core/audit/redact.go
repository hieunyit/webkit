package audit

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"sync"

	"github.com/hieunyit/webkit/go/module"
)

// coreAuditFields is the allowlist (AUD-04/SEC-11) of the Changes keys recorded for each core action. It is declared
// here, next to the redaction, instead of in every core component's AuditActions, so the whole core policy is
// reviewable in one place. A module declares its own with module.AuditAction.WithFields; AuditEntry.Fields
// overrides both for one entry. An action listed with no field records no Changes at all.
var coreAuditFields = map[string][]string{
	// authz / audit
	"authz.permission_denied": {"permission", "route", "code"},
	"security.bulk_read":      {"actor", "records"},
	"audit.export":            {"format", "rows", "from", "to"},
	// iam: users
	"user.invited":                  {"locale", "group_ids", "role_bindings_count", "grants_super_admin"},
	"user.updated":                  {"name", "locale", "disable_at"},
	"user.disabled":                 {"transfer_to_user_id"},
	"user.ownership_transferred":    {"kind", "module", "to_user_id", "count"},
	"user.sessions_revoked":         {"revoked_count"},
	"user.api_token_revoked":        {"user_id", "name"},
	"service_account.created":       {"name", "owner_user_id"},
	"service_account.updated":       {"name", "description", "owner_user_id"},
	"service_account.token_created": {"service_account_id", "name", "permissions", "expires_at"},
	"service_account.token_revoked": {"service_account_id"},
	// iam: groups
	"group.created":        {"name"},
	"group.updated":        {"name", "description"},
	"group.deleted":        {"name"},
	"group.member_added":   {"user_id", "expires_at", "source", "grants_super_admin"},
	"group.member_updated": {"user_id", "expires_at"},
	"group.member_removed": {"user_id", "source", "cause"},
	// rbac
	"role.created":               {"name", "permissions"},
	"role.updated":               {"name", "permissions"},
	"role.deleted":               {"name"},
	"role_binding.created":       {"subject_type", "subject_id", "role_id", "role_code", "scope", "expires_at"},
	"role_binding.updated":       {"expires_at"},
	"role_binding.deleted":       {"subject_type", "subject_id", "user_id", "role_id", "scope", "scope_module", "scope_kind", "scope_id", "cause"},
	"role_binding.scope_cleaned": {"module", "kind", "deleted_count"},
	// settings: the keys of settings.update are the registered setting keys (added in SetRegistry); test_email
	// records no address (an e-mail is direct personal data, AUD-05 keeps it out of audit_events).
	"settings.update":     {},
	"settings.test_email": {},
	// sso / scim
	"sso.login":                 {"method", "new_device"},
	"sso.link":                  {"issuer", "confirmed"},
	"sso.unlink":                {"identity_id"},
	"sso.provision":             {"provider_id", "issuer"},
	"sso.break_glass":           {"method"},
	"sso.group_mapping_created": {"idp_group", "group_id"},
	"sso.group_mapping_deleted": {},
	"sso.id_token_invalid":      {"provider", "stage", "reason"},
	"scim.token_created":        {"name"},
	"scim.user_created":         {"email_domain"},
	"scim.group_created":        {"name", "members"},
	"scim.group_updated":        {"op", "ops"},
	"scim.group_deleted":        {"name"},
	// auth / me
	"auth.admin_created":      {"via", "super_admin", "grants_super_admin"},
	"auth.login":              {"method", "new_device"},
	"auth.login_failed":       {"method"},
	"auth.mfa_failed":         {"amr"},
	"auth.mfa_enrolled":       {"type"},
	"auth.mfa_factor_added":   {"factor_id"},
	"auth.mfa_factor_removed": {"factor_id"},
	"auth.password_reset":     {"kind"},
	"auth.session_revoked":    {"count"},
	"auth.api_token_created":  {"name", "permissions", "expires_at"},
	"me.profile_updated":      {"name", "locale"},
	// dataio / jobs / notify / privacy
	"dataio.import.commit":       {"kind", "batch_id", "committed", "skipped"},
	"dataio.export.create":       {"kind", "format"},
	"dataio.export.sync":         {"kind", "rows", "format"},
	"dataio.export.download":     {"size", "content_type"},
	"job.cancelled":              {"kind", "status"},
	"job.retried":                {"kind", "attempt"},
	"email_template.updated":     {"code", "locale", "subject", "body_text", "version_before"},
	"privacy.notice.publish":     {"version"},
	"privacy.notice.acknowledge": {"version"},
}

// fieldsFor returns the allowlist of action and whether one is registered: AuditEntry.Fields, then the module's
// AuditAction.Fields, then coreAuditFields.
func (s *Service) fieldsFor(e module.AuditEntry) ([]string, bool) {
	if e.Fields != nil {
		return e.Fields, true
	}
	s.mu.RLock()
	f, ok := s.actionFields[e.Action]
	s.mu.RUnlock()
	if ok {
		return f, true
	}
	f, ok = coreAuditFields[e.Action]
	return f, ok
}

var warnedActions sync.Map

// RedactChanges applies the AUD-04 allowlist to changes, then the denylist (password, token, secret, ... at every
// level). Values are first normalized through JSON (structs become objects).
//
// registered: only the keys in allow are kept; the top-level "before"/"after" objects are structural and filtered
// by allow in turn, so {"before": {...}, "after": {...}} diffs work unchanged.
//
// not registered (backward compatible default): scalars, lists of scalars and {"before","after"} pairs of those are
// kept; free-form nested objects are dropped and dropped reports true (the caller logs it once per action).
func RedactChanges(changes map[string]any, allow []string, registered bool) (out map[string]any, dropped bool) {
	out = map[string]any{}
	if len(changes) == 0 {
		return out, false
	}
	norm := normalize(changes)
	if registered {
		set := make(map[string]bool, len(allow))
		for _, k := range allow {
			set[k] = true
		}
		for k, v := range norm {
			if isForbiddenKey(k) {
				continue
			}
			if k == "before" || k == "after" {
				if m, ok := v.(map[string]any); ok {
					out[k] = keepKeys(m, set)
				} else if isFlat(v) {
					out[k] = v
				}
				continue
			}
			if set[k] {
				out[k] = sanitizeValue(v)
			}
		}
		return out, false
	}
	for k, v := range norm {
		if isForbiddenKey(k) {
			continue
		}
		switch {
		case isFlat(v):
			out[k] = v
		case (k == "before" || k == "after") && isObject(v):
			kept := map[string]any{}
			for ik, iv := range v.(map[string]any) {
				if isForbiddenKey(ik) {
					continue
				}
				if isFlat(iv) {
					kept[ik] = iv
				} else {
					dropped = true
				}
			}
			out[k] = kept
		case isPair(v):
			out[k] = sanitizeValue(v)
		default:
			dropped = true
		}
	}
	return out, dropped
}

func keepKeys(m map[string]any, set map[string]bool) map[string]any {
	out := map[string]any{}
	for k, v := range m {
		if set[k] && !isForbiddenKey(k) {
			out[k] = sanitizeValue(v)
		}
	}
	return out
}

func normalize(in map[string]any) map[string]any {
	raw, err := json.Marshal(in)
	if err != nil {
		return SanitizeChanges(in) // unmarshalable value: keep the former behaviour (denylist only)
	}
	var out map[string]any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if dec.Decode(&out) != nil {
		return SanitizeChanges(in)
	}
	return out
}

func isScalar(v any) bool {
	switch v.(type) {
	case nil, string, bool, json.Number, float64, float32, int, int32, int64, uint, uint32, uint64:
		return true
	}
	return false
}

// isFlat: a scalar or a list of scalars.
func isFlat(v any) bool {
	if isScalar(v) {
		return true
	}
	if l, ok := v.([]any); ok {
		for _, it := range l {
			if !isScalar(it) {
				return false
			}
		}
		return true
	}
	return false
}

func isObject(v any) bool { _, ok := v.(map[string]any); return ok }

// isPair: {"before": flat, "after": flat} (either may be missing).
func isPair(v any) bool {
	m, ok := v.(map[string]any)
	if !ok || len(m) == 0 {
		return false
	}
	for k, x := range m {
		if (k != "before" && k != "after") || !isFlat(x) {
			return false
		}
	}
	return true
}

// redact is InTx's entry point: the allowlist of e, then the denylist; a dropped free-form object of an
// unregistered action is logged once per action.
func (s *Service) redact(e module.AuditEntry) map[string]any {
	allow, registered := s.fieldsFor(e)
	out, dropped := RedactChanges(e.Changes, allow, registered)
	if dropped {
		if _, seen := warnedActions.LoadOrStore(e.Action, true); !seen {
			slog.Warn("audit: free-form nested object dropped from changes; declare the action's allowed fields "+
				"(module.AuditAction.WithFields) to record it (AUD-04)", "action", e.Action)
		}
	}
	return out
}
