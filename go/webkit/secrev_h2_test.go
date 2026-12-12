package webkit

import (
	"strings"
	"testing"

	"github.com/hieunyit/webkit/go/internal/core/notify"
	"github.com/hieunyit/webkit/go/internal/platform/keys"
)

func TestSECREV_H2_EmailSealedRoundTrip(t *testing.T) {
	t.Setenv("WEBKIT_KEYS_TOTP", "1:MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=")
	s, err := sealEmail(notify.SealedContent{Subject: "s", BodyText: "link https://x?token=SECRET", Data: map[string]any{"link": "SECRET"}})
	if err != nil || strings.Contains(s, "SECRET") {
		t.Fatalf("%v %q", err, s)
	}
	b, err := openEmail(s)
	if err != nil || !strings.Contains(string(b), "SECRET") {
		t.Fatalf("open: %v", err)
	}
}

// TestSECREV_G7c_JobSealKey: queued payloads are sealed under WEBKIT_KEYS_JOB_SEAL when set, otherwise under an HKDF
// sub-key of WEBKIT_KEYS_TOTP (never the TOTP key itself); pre-upgrade payloads sealed directly by TOTP still open.
func TestSECREV_G7c_JobSealKey(t *testing.T) {
	const totp = "1:MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY="
	const jobKey = "1:QUJDREVGR0hJSktMTU5PUFFSU1RVVldYWVowMTIzNDU="
	t.Setenv("WEBKIT_KEYS_TOTP", totp)
	t.Setenv("WEBKIT_KEYS_JOB_SEAL", "")
	derived, err := sealEmail(notify.SealedContent{Subject: "s", BodyText: "b"})
	if err != nil {
		t.Fatal(err)
	}
	totpRing, _ := keys.Parse(totp)
	if _, err := totpRing.Open(sealPurposeEmail, derived); err == nil {
		t.Fatal("payload must not be openable with the raw TOTP key")
	}
	if _, err := openEmail(derived); err != nil {
		t.Fatalf("derived-key round trip: %v", err)
	}
	// Dedicated key: not openable with the derived (TOTP) one, and the TOTP key is irrelevant.
	t.Setenv("WEBKIT_KEYS_JOB_SEAL", jobKey)
	own, err := sealEmail(notify.SealedContent{Subject: "s", BodyText: "b"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := openEmail(own); err != nil {
		t.Fatalf("dedicated key round trip: %v", err)
	}
	t.Setenv("WEBKIT_KEYS_TOTP", "1:ZmVkY2JhOTg3NjU0MzIxMGZlZGNiYTk4NzY1NDMyMTA=")
	if _, err := openEmail(own); err != nil {
		t.Fatalf("rotating TOTP must not affect a dedicated job key: %v", err)
	}
	// Legacy payload (sealed directly under TOTP before G7c) still opens.
	t.Setenv("WEBKIT_KEYS_TOTP", totp)
	t.Setenv("WEBKIT_KEYS_JOB_SEAL", "")
	legacy, _ := totpRing.Seal(sealPurposeEmail, []byte(`{"subject":"old"}`))
	if b, err := openEmail(legacy); err != nil || !strings.Contains(string(b), "old") {
		t.Fatalf("legacy payload: %v", err)
	}
}
