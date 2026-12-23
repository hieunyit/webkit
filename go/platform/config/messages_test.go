package config

import (
	"errors"
	"regexp"
	"strings"
	"testing"
)

// CQ-10: the production run of DX-04 (no env, deploy_env production) lists every problem in one error, each
// starting with its key and saying what to do, without ticket ids or configured secrets.
func TestCQ10_ValidationErrorListsEveryProblemOnce(t *testing.T) {
	const pass = "hunter2pw"
	t.Setenv("WEBKIT_DB_URL", "postgres://u:"+pass+"@db/webkit?sslmode=require")
	t.Setenv("WEBKIT_REDIS_URL", "redis://:"+pass+"@redis:6379/0")
	t.Setenv("WEBKIT_SMTP_URL", "smtp://u:"+pass+"@mail:25?tls=none")
	c := writeCfg(t, "app: {name: Demo, base_url: \"https://x.example.com\"}\naudit: {tamper_evidence: hash_chain}\n")
	err := c.Validate()
	var verr *ValidationError
	if !errors.As(err, &verr) {
		t.Fatalf("want *ValidationError, got %T %v", err, err)
	}
	keys := []string{"audit.tamper_evidence", "keys.page_token", "db.url", "redis.url", "smtp.url"}
	if len(verr.Problems) != len(keys) {
		t.Fatalf("problems = %q", verr.Problems)
	}
	for i, k := range keys {
		if p := verr.Problems[i]; !strings.HasPrefix(p, k+": ") && !strings.HasPrefix(p, k+" (line ") {
			t.Errorf("problem %d = %q, want key %s first", i, verr.Problems[i], k)
		}
	}
	msg := err.Error()
	if !strings.HasPrefix(msg, "invalid config: ") || strings.Count(msg, "invalid config") != 1 {
		t.Errorf("message = %q", msg)
	}
	if regexp.MustCompile(`SECREV|SEC-\d|SSO-\d|\([A-Z]+-[A-Z]?\d+\)`).MatchString(msg) {
		t.Errorf("ticket id in %q", msg)
	}
	if strings.Contains(msg, pass) {
		t.Fatalf("a secret leaks: %q", msg)
	}
	for _, want := range []string{"openssl rand -base64 32", "WEBKIT_APP_DEPLOY_ENV=dev", "tls=starttls"} {
		if !strings.Contains(msg, want) {
			t.Errorf("hint %q missing: %q", want, msg)
		}
	}
	if again := c.Validate(); again.Error() != msg {
		t.Errorf("order not stable:\n%s\n%s", msg, again)
	}
}
