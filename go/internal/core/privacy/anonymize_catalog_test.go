package privacy

import (
	"context"
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// COR-02: guard against the N-01 regression (a migration adds a table with credentials or personal data and
// anonymize-copy silently leaves it in the staging copy, as happened with machine_tx). Every table of schema core
// must be in exactly one of the three groups below, and every column of a kept table whose name looks sensitive
// must be reviewed in anonymizeCatalogColumns. A new table or column fails this test until someone decides.
//
// To fix a failure: add the table to anonymizeCatalogEmptied (and to the DELETE queries of queries/privacy.sql and
// cor01Emptied/cor01Seed), to anonymizeCatalogScrubbed (with the query that rewrites it), or to
// anonymizeCatalogByDesign with the reason it may stay as it is. Never skip the test.

// anonymizeCatalogEmptied: tables anonymize-copy deletes every row of. Value: the query of queries/privacy.sql that
// does it (the test checks that it contains DELETE FROM core.<table>, or the FK that cascades).
var anonymizeCatalogEmptied = map[string]string{
	"api_tokens":              "DeleteAllMachineSecrets",
	"audit_plugin_pending":    "DeleteAllQueuedPII",
	"audit_plugin_quarantine": "DeleteAllAuditQuarantine",
	"auth_throttle":           "DeleteAllQueuedPII",
	"email_changes":           "DeleteAllAuthSecrets",
	"event_deliveries":        "DeleteAllQueuedPII",
	"exports":                 "DeleteAllDataIO",
	"exports_chunks":          "DeleteAllDataIO",
	"human_tx_proofs":         "DeleteAllMachineSecrets",
	"idempotency_keys":        "DeleteAllQueuedPII",
	"import_rows":             "DeleteAllDataIO",
	"imports":                 "DeleteAllDataIO",
	"invitations":             "DeleteAllAuthSecrets",
	"jobs":                    "DeleteAllQueuedPII",
	"known_devices":           "DeleteAllAuthSecrets",
	"machine_credentials":     "DeleteAllMachineSecrets",
	"machine_tx_proofs":       "DeleteAllMachineSecrets",
	"mfa_factors":             "DeleteAllAuthSecrets",
	"notifications":           "DeleteAllQueuedPII",
	"outbox_events":           "DeleteAllQueuedPII",
	"password_resets":         "DeleteAllAuthSecrets",
	"rate_limits":             "DeleteAllQueuedPII",
	"recovery_codes":          "DeleteAllAuthSecrets",
	"scim_tokens":             "DeleteAllMachineSecrets",
	"sessions":                "DeleteAllSessions",
	"webauthn_credentials":    "cascade:mfa_factors", // ON DELETE CASCADE from core.mfa_factors
}

// anonymizeCatalogScrubbed: tables whose rows stay but whose personal or credential columns are rewritten. Value: the
// query that does it (it must mention core.<table>), or "trigger:<table>" for a table a trigger keeps in step.
var anonymizeCatalogScrubbed = map[string]string{
	"audit_pii":         "ScrubAuditPIIRow",
	"credentials":       "InvalidateAllPasswords",
	"identities":        "ScrubAllIdentities",
	"login_events":      "ClearAllLoginEventPII",
	"user_name_words":   "trigger:users", // core.user_name_words_sync rebuilds it when AnonymizeAllUsers renames users
	"user_privacy_keys": "DestroyAllPrivacyKeys",
	"users":             "AnonymizeAllUsers",
}

// anonymizeCatalogByDesign: tables kept as they are, with the reason. Rows that may still carry free text an admin
// typed (reasons, names, saved filters) are listed in the runbook as "check by hand".
var anonymizeCatalogByDesign = map[string]string{
	"anonymization_requests":      "user ids and completion state; reason is admin free text (runbook: check by hand)",
	"audit_chain_head":            "hash-chain head, no personal data",
	"audit_events":                "append-only hash chain: personal data lives in audit_pii (pii_digest); changes/reason are runbook check-by-hand",
	"audit_hash_epoch":            "chain configuration",
	"email_templates":             "product configuration",
	"event_subscriptions":         "configuration",
	"goose_db_version":            "migration bookkeeping",
	"group_members":               "membership ids, needed for staging authorization tests",
	"group_name_words":            "search words of group names (configuration, not people)",
	"groups":                      "group configuration",
	"idp_group_mappings":          "IdP group names to groups (configuration)",
	"job_schedules":               "configuration",
	"locks":                       "advisory lock names",
	"notification_preferences":    "per-user booleans, no personal values",
	"permissions":                 "catalog",
	"plugin_grants":               "plugin configuration",
	"plugin_integrations":         "approved plugin policies (configuration)",
	"plugin_migrating":            "transient migration marker",
	"plugin_notify_rate":          "per-plugin counters",
	"plugin_read_grants":          "plugin configuration",
	"plugins":                     "plugin state",
	"privacy_acknowledgements":    "user id + notice version",
	"privacy_notices":             "published notice text",
	"reports":                     "saved report definitions (runbook: check by hand)",
	"role_bindings":               "authorization ids, needed for staging",
	"role_permissions":            "catalog",
	"roles":                       "catalog",
	"saved_filters":               "saved queries (runbook: check by hand)",
	"service_account_controllers": "authorization ids",
	"service_accounts":            "machine identities without secrets (their tokens are in api_tokens / machine_credentials)",
	"storage_chunks":              "blob content owned by the module that wrote it; scrubbed by its AnonymizeProvider (runbook: storage outside the DB is not touched)",
	"storage_namespaces":          "quota counters",
	"storage_objects":             "object metadata owned by the writing module (see storage_chunks)",
	"system_settings":             "settings; secrets are environment-only (SEC-06), never stored here",
	"system_settings_meta":        "settings version",
	"user_preferences":            "UI preferences",
}

// anonymizeSensitiveName matches column names that look like a credential or personal data (COR-02 patterns: hash,
// token, secret, email, ip, phone, key_material, credential; plus password and user_agent).
var anonymizeSensitiveName = regexp.MustCompile(`(^|_)(hash|token|secret|email|ip|phone|credential|password|agent)(_|s?$)|key_material`)

// anonymizeCatalogColumns: every sensitive-looking column of a table that is not emptied, with how it is handled
// ("handled-by: <query>") or why it may stay ("reviewed-not-sensitive: <reason>").
var anonymizeCatalogColumns = map[string]string{
	"audit_chain_head.last_hash":               "reviewed-not-sensitive: chain hash",
	"audit_events.event_hash":                  "reviewed-not-sensitive: chain hash",
	"audit_events.prev_hash":                   "reviewed-not-sensitive: chain hash",
	"audit_events.session_id_hash":             "reviewed-not-sensitive: hash of a session id; every session is deleted",
	"audit_pii.actor_email":                    "handled-by: ScrubAuditPIIRow",
	"audit_pii.ip":                             "handled-by: ScrubAuditPIIRow",
	"audit_pii.user_agent":                     "handled-by: ScrubAuditPIIRow",
	"credentials.password_changed_at":          "reviewed-not-sensitive: timestamp only",
	"credentials.password_hash":                "handled-by: InvalidateAllPasswords",
	"identities.email_at_link":                 "handled-by: ScrubAllIdentities",
	"login_events.ip":                          "handled-by: ClearAllLoginEventPII",
	"login_events.user_agent":                  "handled-by: ClearAllLoginEventPII",
	"notification_preferences.email":           "reviewed-not-sensitive: boolean channel switch",
	"plugin_integrations.approved_policy_hash": "reviewed-not-sensitive: hash of a policy document",
	"plugins.approved_capabilities_hash":       "reviewed-not-sensitive: hash of a capability document",
	"user_privacy_keys.key_material":           "handled-by: DestroyAllPrivacyKeys",
	"users.email":                              "handled-by: AnonymizeAllUsers",
}

var anonymizeQueryName = regexp.MustCompile(`(?m)^-- name: (\w+) `)

// anonymizeQueries reads queries/privacy.sql into name -> SQL.
func anonymizeQueries(t *testing.T) map[string]string {
	t.Helper()
	b, err := os.ReadFile("queries/privacy.sql")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	out := map[string]string{}
	idx := anonymizeQueryName.FindAllStringSubmatchIndex(src, -1)
	for i, m := range idx {
		end := len(src)
		if i+1 < len(idx) {
			end = idx[i+1][0]
		}
		out[src[m[2]:m[3]]] = src[m[0]:end]
	}
	return out
}

// TestCOR02_AnonymizeCatalogStaticConsistency needs no database: the three groups are disjoint, every query they
// name exists and touches the table, the emptied group is exactly what the COR-01 test seeds and checks, and every
// reviewed column is annotated.
func TestCOR02_AnonymizeCatalogStaticConsistency(t *testing.T) {
	queries := anonymizeQueries(t)
	seen := map[string]string{}
	for group, m := range map[string]map[string]string{"emptied": anonymizeCatalogEmptied, "scrubbed": anonymizeCatalogScrubbed, "by-design": anonymizeCatalogByDesign} {
		for tbl, note := range m {
			if prev, dup := seen[tbl]; dup {
				t.Errorf("core.%s is in both %s and %s: a table belongs to exactly one group", tbl, prev, group)
			}
			seen[tbl] = group
			if strings.TrimSpace(note) == "" {
				t.Errorf("core.%s (%s): empty note", tbl, group)
			}
		}
	}
	for tbl, q := range anonymizeCatalogEmptied {
		if parent, ok := strings.CutPrefix(q, "cascade:"); ok {
			if _, ok := anonymizeCatalogEmptied[parent]; !ok {
				t.Errorf("core.%s cascades from core.%s, which is not emptied", tbl, parent)
			}
			continue
		}
		if !strings.Contains(queries[q], "DELETE FROM core."+tbl+" ") && !strings.Contains(queries[q], "DELETE FROM core."+tbl+";") {
			t.Errorf("core.%s: query %s does not exist or does not DELETE FROM core.%s", tbl, q, tbl)
		}
	}
	for tbl, q := range anonymizeCatalogScrubbed {
		if src, ok := strings.CutPrefix(q, "trigger:"); ok {
			if _, ok := anonymizeCatalogScrubbed[src]; !ok {
				t.Errorf("core.%s follows core.%s by trigger, which is not scrubbed", tbl, src)
			}
			continue
		}
		if !strings.Contains(queries[q], "core."+tbl) {
			t.Errorf("core.%s: query %s does not exist or does not touch core.%s", tbl, q, tbl)
		}
	}
	// The emptied group is the list the COR-01 integration test seeds and checks for zero rows.
	want := append([]string(nil), cor01Emptied...)
	got := make([]string, 0, len(anonymizeCatalogEmptied))
	for tbl := range anonymizeCatalogEmptied {
		got = append(got, tbl)
	}
	sort.Strings(want)
	sort.Strings(got)
	if strings.Join(want, ",") != strings.Join(got, ",") {
		t.Errorf("emptied group differs from cor01Emptied:\n catalog %v\n cor01   %v", got, want)
	}
	for col, note := range anonymizeCatalogColumns {
		tbl, _, _ := strings.Cut(col, ".")
		if _, emptied := anonymizeCatalogEmptied[tbl]; emptied {
			t.Errorf("%s: its table is emptied, drop the column entry", col)
		}
		if q, ok := strings.CutPrefix(note, "handled-by: "); ok {
			if _, scrubbed := anonymizeCatalogScrubbed[tbl]; !scrubbed {
				t.Errorf("%s handled by %s but core.%s is not in the scrubbed group", col, q, tbl)
			}
			if !strings.Contains(queries[q], "core."+tbl) {
				t.Errorf("%s: query %s does not exist or does not touch core.%s", col, q, tbl)
			}
		} else if !strings.HasPrefix(note, "reviewed-not-sensitive: ") || len(note) <= len("reviewed-not-sensitive: ") {
			t.Errorf("%s: note must be 'handled-by: <query>' or 'reviewed-not-sensitive: <reason>', got %q", col, note)
		}
	}
}

// TestCOR02_AnonymizeCatalogCoversSchema reads the migrated schema core: every table (partitions excluded) must be
// in exactly one group, every catalog entry must still exist, and every sensitive-looking column of a table that is
// kept must be annotated in anonymizeCatalogColumns.
func TestCOR02_AnonymizeCatalogCoversSchema(t *testing.T) {
	pool := cor01DB(t, "cor02catalog")
	ctx := context.Background()
	rows, err := pool.Query(ctx, `SELECT c.relname, a.attname
		FROM pg_class c
		JOIN pg_namespace n ON n.oid = c.relnamespace
		JOIN pg_attribute a ON a.attrelid = c.oid AND a.attnum > 0 AND NOT a.attisdropped
		WHERE n.nspname = 'core' AND c.relkind IN ('r', 'p') AND NOT c.relispartition
		ORDER BY 1, a.attnum`)
	if err != nil {
		t.Fatal(err)
	}
	columns := map[string][]string{}
	for rows.Next() {
		var tbl, col string
		if err := rows.Scan(&tbl, &col); err != nil {
			t.Fatal(err)
		}
		columns[tbl] = append(columns[tbl], col)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if len(columns) < 50 {
		t.Fatalf("only %d core tables found: migrations did not run?", len(columns))
	}
	group := func(tbl string) []string {
		var g []string
		if _, ok := anonymizeCatalogEmptied[tbl]; ok {
			g = append(g, "emptied")
		}
		if _, ok := anonymizeCatalogScrubbed[tbl]; ok {
			g = append(g, "scrubbed")
		}
		if _, ok := anonymizeCatalogByDesign[tbl]; ok {
			g = append(g, "by-design")
		}
		return g
	}
	tables := make([]string, 0, len(columns))
	for tbl := range columns {
		tables = append(tables, tbl)
	}
	sort.Strings(tables)
	for _, tbl := range tables {
		g := group(tbl)
		switch len(g) {
		case 0:
			t.Errorf("core.%s is not classified for anonymize-copy (COR-02): add it to anonymizeCatalogEmptied, anonymizeCatalogScrubbed or anonymizeCatalogByDesign (columns: %s)", tbl, strings.Join(columns[tbl], ", "))
			continue
		case 1:
		default:
			t.Errorf("core.%s is in several groups: %v", tbl, g)
		}
		if g[0] == "emptied" {
			continue
		}
		for _, col := range columns[tbl] {
			if anonymizeSensitiveName.MatchString(col) {
				if _, ok := anonymizeCatalogColumns[tbl+"."+col]; !ok {
					t.Errorf("core.%s.%s looks sensitive and core.%s is kept (%s): annotate it in anonymizeCatalogColumns (handled-by / reviewed-not-sensitive) or empty the table", tbl, col, tbl, g[0])
				}
			}
		}
	}
	for _, m := range []map[string]string{anonymizeCatalogEmptied, anonymizeCatalogScrubbed, anonymizeCatalogByDesign} {
		for tbl := range m {
			if _, ok := columns[tbl]; !ok {
				t.Errorf("catalog lists core.%s, which no longer exists: remove it", tbl)
			}
		}
	}
	for col := range anonymizeCatalogColumns {
		tbl, name, _ := strings.Cut(col, ".")
		found := false
		for _, c := range columns[tbl] {
			found = found || c == name
		}
		if !found {
			t.Errorf("anonymizeCatalogColumns lists core.%s, which no longer exists: remove it", col)
		}
	}
}
