package audit

import "github.com/hieunyit/webkit/go/internal/platform/metrics"

// securityEventLabel maps a recorded audit action to its webkit_security_events_total label (SEC-27), "" when the
// action is not a security event. changes is the redacted Changes of the entry.
func securityEventLabel(action, result string, changes map[string]any) string {
	// sso.id_token_invalid is counted by the SSO component on every failure (its audit row is rate-limited).
	if result != ResultSuccess {
		return ""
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
