package audit

import "github.com/hieunyit/webkit/go/internal/platform/metrics"

// securityEventLabel maps a recorded audit action to its webkit_security_events_total label (SEC-27), "" when the
// action is not a security event. changes is the redacted Changes of the entry.
func securityEventLabel(action, result string, changes map[string]any) string {
	// sso.id_token_invalid is counted by the SSO component on every failure (its audit row is rate-limited).
	if result != ResultSuccess {
		return ""
	}
	// Indirect grants (COMPLIANCE v5 gap #2): a member added to a group holding super_admin (group.member_added from
	// the admin API, :batchAdd or the IdP group sync), an invitation binding super_admin or joining such a group
	// (user.invited), the CLI create-admin (auth.admin_created). The writer sets grants_super_admin; the key must be
	// in the action's allowlist (coreAuditFields) to survive redaction.
	if g, _ := changes["grants_super_admin"].(bool); g {
		return "rbac.super_admin_granted"
	}
	switch action {
	case "sso.break_glass":
		return "sso.break_glass"
	case "role_binding.created":
		if changes["role_code"] == "super_admin" {
			return "rbac.super_admin_granted"
		}
	case "auth.mfa_reset", "user.mfa_reset":
		return "mfa.reset"
	case "auth.mfa_factor_removed":
		return "mfa.disabled"
	case "security.bulk_read":
		return "security.bulk_read"
	case "dataio.export.create", "dataio.export.sync":
		return "export.created"
	case "dataio.export.download":
		return "export.downloaded"
	case "plugin.disabled": // PLATFORM-EXT-PLAN §1.3: disabling a security_relevant plugin raises a security event
		if v, _ := changes["security_relevant"].(bool); v {
			return "plugin.security_disabled"
		}
	case "plugin.tripped":
		return "plugin.tripped"
	}
	return ""
}

// countSecurityEvent increments webkit_security_events_total when the entry is a security event. It runs when the
// row is written in the caller's transaction, so a rolled-back write may still have been counted (alerting prefers
// a rare false positive over a missed event).
func countSecurityEvent(action, result string, changes map[string]any) {
	if l := securityEventLabel(action, result, changes); l != "" {
		metrics.SecurityEvents.WithLabelValues(l).Inc()
	}
}
