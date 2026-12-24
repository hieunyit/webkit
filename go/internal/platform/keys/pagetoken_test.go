package keys

import "testing"

// B7-P: keys.page_token of the loaded configuration is the page-token secret; without one, env
// WEBKIT_KEYS_PAGE_TOKEN still applies (unchanged behaviour when only the env is set).
func TestB7P_PageTokenFromConfigThenEnv(t *testing.T) {
	t.Cleanup(ResetPageToken)
	t.Setenv("WEBKIT_KEYS_PAGE_TOKEN", "from-env")
	if got := PageToken(); got != "from-env" {
		t.Fatalf("env only: %q", got)
	}
	SetPageToken("from-config")
	if got := PageToken(); got != "from-config" {
		t.Fatalf("config: %q", got)
	}
	SetPageToken("") // no value in the configuration: the earlier one stays
	if got := PageToken(); got != "from-config" {
		t.Fatalf("empty config value: %q", got)
	}
	ResetPageToken()
	if got := PageToken(); got != "from-env" {
		t.Fatalf("after reset: %q", got)
	}
}
