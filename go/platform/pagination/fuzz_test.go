package pagination

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"testing"

	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/internal/platform/keys"
)

// TST-10: page tokens are attacker-controlled input. The decoders must never panic, must reject with a typed API error
// and must accept nothing that was not signed with the server key.

var fuzzKey = []byte("fuzz-page-token-key-0123456789abcdef")

func fuzzSign(payload []byte) string {
	mac := hmac.New(sha256.New, fuzzKey)
	mac.Write(payload)
	return base64.RawURLEncoding.EncodeToString(payload) + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func requireTyped(t *testing.T, err error) {
	t.Helper()
	var e *apierr.Error
	if err != nil && !errors.As(err, &e) {
		t.Fatalf("untyped error %T: %v", err, err)
	}
}

// Arbitrary tokens, checked against a key the seeds were not signed with: only the empty token may be accepted.
func FuzzPageTokenUnsigned(f *testing.F) {
	s := "a"
	for _, tok := range []string{"", ".", "..", "a.b", "1.e30.AAAA", "-1.e30.", "99999999999999999999.a.b",
		EncodeKeyset(fuzzKey, "f", []*string{&s, nil}), EncodeOffset(fuzzKey, 10, "f")} {
		f.Add(tok)
	}
	other := []byte("a-different-key-that-signed-nothing!")
	ring, err := keys.NewFromMap(map[int][]byte{1: other})
	if err != nil {
		f.Fatal(err)
	}
	codec := NewCodec(ring)
	f.Fuzz(func(t *testing.T, tok string) {
		vals, err := DecodeKeyset(other, tok, "f", 2)
		requireTyped(t, err)
		if err == nil && (tok != "" || vals != nil) {
			t.Fatalf("keyset accepted unsigned token %q", tok)
		}
		off, err := DecodeOffset(other, tok, "f")
		requireTyped(t, err)
		if err == nil && (tok != "" || off != 0) {
			t.Fatalf("offset accepted unsigned token %q", tok)
		}
		_, err = codec.Decode(tok, "f")
		requireTyped(t, err)
		if err == nil {
			t.Fatalf("codec accepted unsigned token %q", tok)
		}
	})
}

// Correctly signed but arbitrary payloads reach the JSON layer: what is accepted must still be well formed.
func FuzzPageTokenSignedPayload(f *testing.F) {
	for _, p := range []string{``, `null`, `{}`, `[]`, `{"k":["a",null],"f":"f"}`, `{"o":10,"f":"f"}`,
		`{"o":-1,"f":"f"}`, `{"o":1e309,"f":"f"}`, `{"k":[1,2],"f":"f"}`, `{"k":null,"f":"f"}`} {
		f.Add([]byte(p))
	}
	f.Fuzz(func(t *testing.T, payload []byte) {
		tok := fuzzSign(payload)
		vals, err := DecodeKeyset(fuzzKey, tok, "f", 2)
		requireTyped(t, err)
		if err == nil && len(vals) != 2 {
			t.Fatalf("keyset accepted %d values from %q", len(vals), payload)
		}
		off, err := DecodeOffset(fuzzKey, tok, "f")
		requireTyped(t, err)
		if err == nil && off < 0 {
			t.Fatalf("offset accepted %d from %q", off, payload)
		}
	})
}
