package config

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestValidationOrderAndWarnings(t *testing.T) {
	const shortToken = "8byteKey"
	const parseValue = "private-duration"
	const dsn = "postgres://test:private-password@db/webkit?sslmode=disable"
	t.Setenv("WEBKIT_KEYS_PAGE_TOKEN", shortToken)
	t.Setenv("WEBKIT_POLICIES_SESSION_IDLE", parseValue)
	t.Setenv("WEBKIT_DB_URL", dsn)
	t.Setenv("WEBKIT_CONFIG_WARN_UNKNOWN", "false")

	const weakToken = "WEBKIT_KEYS_PAGE_TOKEN is 8 bytes, use at least 32 random bytes, e.g. $(openssl rand -base64 32)"
	warnings := []Warning{
		{Key: "keys.page_token", Message: weakToken},
		{Key: "limits.import_max_rows", Line: 4, Message: "not a valid int, using the default (webkit.yaml line 4)"},
		{Key: "policies.session_idle", Message: "not a valid duration, using the default (env WEBKIT_POLICIES_SESSION_IDLE)"},
	}
	for _, env := range []string{"dev", "staging", "production"} {
		for _, strict := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/strict=%v", env, strict), func(t *testing.T) {
				t.Setenv("WEBKIT_CONFIG_STRICT", fmt.Sprint(strict))
				c := writeCfg(t, fmt.Sprintf("app: {name: Demo, base_url: invalid, deploy_env: %s}\ndb: {max_conns: 0}\nlimits:\n  import_max_rows: invalid\n  page_size_max: 201\n", env))
				out := captureDefaultLog(t)
				if got := c.Warnings(); !slices.Equal(got, warnings) {
					t.Fatalf("Warnings() = %#v, want %#v", got, warnings)
				}

				problems := []string{
					"app.base_url (line 1): must be a valid http/https URL",
					"db.max_conns (line 2): must be between 1 and 1000",
					"limits.page_size_max (line 5): must be between 1 and 200",
				}
				var logMessages []string
				reported := warnings
				if env == "production" {
					problems = append(problems,
						"keys.page_token: "+weakToken+" (required when app.deploy_env=production, whatever config.strict says)",
						`db.url: sslmode must be verify-full on every host when app.deploy_env=production (got "disable"); for local development set WEBKIT_APP_DEPLOY_ENV=dev`)
					reported = warnings[1:]
				}
				for _, w := range reported {
					if strict {
						problems = append(problems, w.Key+": "+w.Message+" (config.strict)")
					} else {
						logMessages = append(logMessages, "config "+w.Key+": "+w.Message)
					}
				}
				if strict {
					problems = append(problems, strictHint)
				}
				if env == "production" {
					logMessages = append(logMessages, "config audit.tamper_evidence: "+auditChainAdvice)
				}

				var validationErr *ValidationError
				err := c.Validate()
				if !errors.As(err, &validationErr) || !slices.Equal(validationErr.Problems, problems) {
					t.Fatalf("Validate() = %v, want %#v", err, problems)
				}
				var gotMessages []string
				for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
					if _, msg, ok := strings.Cut(line, ` level=WARN msg="`); ok {
						msg, _, _ = strings.Cut(msg, `" key=`)
						gotMessages = append(gotMessages, msg)
					}
				}
				if !slices.Equal(gotMessages, logMessages) {
					t.Fatalf("warning logs = %#v, want %#v", gotMessages, logMessages)
				}
				for _, value := range []string{shortToken, parseValue, "private-password"} {
					if strings.Contains(err.Error(), value) || strings.Contains(out.String(), value) {
						t.Errorf("validation output exposes configured value %q", value)
					}
				}
			})
		}
	}
}
