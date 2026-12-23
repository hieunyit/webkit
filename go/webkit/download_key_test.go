package webkit

import (
	"crypto/hmac"
	"crypto/sha256"
	"testing"

	"github.com/hieunyit/webkit/go/platform/config"
)

// COR-05: the download key is derived from the same keys.page_token the config validates, and the derivation is
// unchanged (links signed before the upgrade keep verifying).
func TestCOR05_DownloadKeyFromConfig(t *testing.T) {
	t.Setenv("WEBKIT_KEYS_PAGE_TOKEN", "0123456789abcdef0123456789abcdef")
	mac := hmac.New(sha256.New, []byte("0123456789abcdef0123456789abcdef"))
	mac.Write([]byte("webkit/storage/download/v1"))
	if got := storageConfig(&config.Config{}).DownloadKey; !hmac.Equal(got, mac.Sum(nil)) {
		t.Fatal("download key changed")
	}
}
