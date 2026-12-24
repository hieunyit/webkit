package keys

import (
	"os"
	"sync/atomic"
)

// pageToken is keys.page_token of the loaded configuration (B7-P), set once by the app at Build.
var pageToken atomic.Pointer[string]

// SetPageToken records keys.page_token of the loaded configuration as the page-token secret of this process. The app
// calls it at Build, before any module Init, so every page-token signer (pagination.KeyFor, the rbac and iam keyset
// keys, storage downloads) uses the one value the configuration validated and warned about.
// An empty secret changes nothing (the env fallback of PageToken applies).
func SetPageToken(secret string) {
	if secret != "" {
		pageToken.Store(&secret)
	}
}

// ResetPageToken forgets the value of SetPageToken (tests that build several apps in one process).
func ResetPageToken() { pageToken.Store(nil) }

// PageToken returns the page-token secret: keys.page_token from SetPageToken when it is set (non-empty), else env
// WEBKIT_KEYS_PAGE_TOKEN (the source of keys.page_token, read directly when no configuration was loaded, e.g. in
// tests), "" when neither is set.
func PageToken() string {
	if p := pageToken.Load(); p != nil {
		return *p
	}
	return os.Getenv("WEBKIT_KEYS_PAGE_TOKEN")
}
