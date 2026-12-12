// Package pluginiso isolates plugins at the Postgres layer and at the process boundary (PLATFORM-EXT-PLAN 1.9.2,
// 1.9.4; plugin-contract.md §4):
//
//   - every plugin logs in as its own role webkit_plugin_<id> with its own password and its own pgx pool; the role has
//     no privilege on core.*, reads the core through the core_api views its manifest declares (core_read) and writes to
//     it only through the SECURITY DEFINER functions core_api.audit_append / publish_event / enqueue_job
//     (migration 202612201100_core_api.sql), so plugin data, its audit trail, its events and its jobs commit in one
//     transaction on the plugin pool;
//   - roles, grants and the core.plugin_grants allowlists are created at migrate time (Provision), never by the app;
//   - Deps.HTTP is an egress-allowlisted client that checks the IP at dial time; Deps.Secrets reads only the declared
//     WEBKIT_PLUGIN_<ID>_* variables.
//
// docs/guides/plugin-isolation.md explains the model and its residual risks.
package pluginiso

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/hieunyit/webkit/go/module"
)

// RolePrefix prefixes every plugin login role.
const RolePrefix = "webkit_plugin_"

var idRe = regexp.MustCompile(`^[a-z][a-z0-9_]{1,30}$`)

// RoleName is the Postgres login role of plugin id.
func RoleName(id string) string { return RolePrefix + id }

// EnvPrefix is the prefix of every environment variable that belongs to plugin id: WEBKIT_PLUGIN_<ID>_.
func EnvPrefix(id string) string { return "WEBKIT_PLUGIN_" + strings.ToUpper(id) + "_" }

// PasswordEnv is the variable holding the DB password of plugin id (Helm: the per-plugin DB Secret).
func PasswordEnv(id string) string { return EnvPrefix(id) + "DB_PASSWORD" }

// URLEnv optionally holds a complete DSN for plugin id (it must log in as RoleName(id)); it wins over PasswordEnv.
func URLEnv(id string) string { return EnvPrefix(id) + "DB_URL" }

// CoreViews are the core_api views a plugin may declare in capabilities.core_read.
// users_contact (P5) adds e-mail to users_public, for plugins whose API returns a UserRef.
// R1: users_directory (id, name, status, created_at; no e-mail) and group_member_counts (group_id, n).
// R2: the aggregate-only stats_* views (migration 202612231100, no PII; see docs/guides/reporting.md).
var CoreViews = []string{"users_public", "users_contact", "groups_public", "group_members_public",
	"users_directory", "group_member_counts",
	"stats_users_by_status", "stats_logins_daily", "stats_audit_daily", "stats_jobs", "stats_plugins"}

// ValidID reports whether id can name a plugin role and schema.
func ValidID(id string) error {
	if !idRe.MatchString(id) {
		return fmt.Errorf("pluginiso: invalid plugin id %q (want %s)", id, idRe)
	}
	if module.IsReservedPluginName(id) {
		return fmt.Errorf("pluginiso: plugin id %q is reserved by the core", id)
	}
	if strings.HasSuffix(id, "_api") { // R1: <id>_api is the export schema of plugin <id>
		return fmt.Errorf("pluginiso: plugin id %q must not end in _api", id)
	}
	return nil
}
