package keys

import (
	"bytes"
	"encoding/base64"
	"testing"
)

func TestOPS06_KeyringParseRotateAndVerify(t *testing.T) {
	k1 := bytes.Repeat([]byte{0x01}, 32)
	k2 := bytes.Repeat([]byte{0x02}, 32)
	raw := "1:" + base64.StdEncoding.EncodeToString(k1) + ",v2:" + base64.StdEncoding.EncodeToString(k2)

	ring, err := Parse(raw)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	if ring.Current() != 2 || len(ring.Versions()) != 2 {
		t.Fatalf("unexpected versions: cur=%d vers=%v", ring.Current(), ring.Versions())
	}

	// Sign uses latest version (2)
	data := []byte("payload")
	ver, sig, err := ring.Sign(data)
	if err != nil || ver != 2 || !ring.Verify(2, data, sig) || ring.Verify(1, data, sig) {
		t.Fatalf("sign/verify mismatch: ver=%d err=%v", ver, err)
	}

	// Signatures made with v1 remain valid after v2 is added (OPS-06)
	ringV1, err := NewFromMap(map[int][]byte{1: k1})
	if err != nil {
		t.Fatal(err)
	}
	v1, sig1, err := ringV1.Sign(data)
	if err != nil || v1 != 1 || !ring.Verify(v1, data, sig1) {
		t.Fatalf("rotated verify failed: v1=%d err=%v", v1, err)
	}

	// Format round-trip & Generate
	gen, err := Generate()
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := Parse(gen.Format())
	if err != nil || !bytes.Equal(parsed.Key(1), gen.Key(1)) {
		t.Fatalf("round-trip failed: %v", err)
	}

	// Invalid keyrings rejected
	for _, bad := range []string{"", "badentry", "0:AAAAAAAAAAAAAAAAAAAAAA==", "1:short"} {
		if _, err := Parse(bad); err == nil {
			t.Fatalf("expected error for %q", bad)
		}
	}
}
