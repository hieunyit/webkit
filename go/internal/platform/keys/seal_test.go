package keys

import (
	"strings"
	"testing"
)

func TestSECREV_H2_SealOpen(t *testing.T) {
	k, _ := NewFromMap(map[int][]byte{1: []byte("0123456789abcdef0123456789abcdef")})
	s, err := k.Seal("p", []byte("https://x/reset?token=SECRET"))
	if err != nil || strings.Contains(s, "SECRET") {
		t.Fatalf("seal: %v %q", err, s)
	}
	b, err := k.Open("p", s)
	if err != nil || string(b) != "https://x/reset?token=SECRET" {
		t.Fatalf("open: %v %q", err, b)
	}
	if _, err := k.Open("other", s); err == nil {
		t.Fatal("purpose must be bound")
	}
	k2, _ := NewFromMap(map[int][]byte{1: []byte("0123456789abcdef0123456789abcdef"), 2: []byte("fedcba9876543210fedcba9876543210")})
	if b, err := k2.Open("p", s); err != nil || len(b) == 0 {
		t.Fatalf("rotation open: %v", err)
	}
}

func TestSECREV_G7c_DeriveIsLabelledAndRotationAligned(t *testing.T) {
	root, _ := NewFromMap(map[int][]byte{1: []byte("0123456789abcdef0123"), 2: []byte("fedcba9876543210fedc")})
	a, err := root.Derive("job-seal")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := root.Derive("other")
	s, _ := a.Seal("p", []byte("x"))
	if _, err := root.Open("p", s); err == nil {
		t.Fatal("derived ciphertext must not open under the root key")
	}
	if _, err := b.Open("p", s); err == nil {
		t.Fatal("different labels must give different keys")
	}
	if got, err := a.Open("p", s); err != nil || string(got) != "x" {
		t.Fatalf("%v %q", err, got)
	}
	if a.cur != 2 || len(a.keys) != 2 {
		t.Fatalf("versions must carry over: cur=%d n=%d", a.cur, len(a.keys))
	}
}
