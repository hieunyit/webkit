package pagination

// PRF-08: the signed keyset cursor of every list page.

import "testing"

func BenchmarkKeysetEncode(b *testing.B) {
	codec := NewKeysetCodec([]byte("0123456789abcdef0123456789abcdef"))
	at, id := "2026-01-01 00:00:00+00", "0199f1b2-7c3a-7d10-9b1e-000000000001"
	keys := []*string{&at, &id}
	b.ReportAllocs()
	for b.Loop() {
		_ = codec.EncodeCursor("filterhash", keys)
	}
}

func BenchmarkKeysetDecode(b *testing.B) {
	codec := NewKeysetCodec([]byte("0123456789abcdef0123456789abcdef"))
	at, id := "2026-01-01 00:00:00+00", "0199f1b2-7c3a-7d10-9b1e-000000000001"
	tok := codec.EncodeCursor("filterhash", []*string{&at, &id})
	b.ReportAllocs()
	for b.Loop() {
		if _, err := codec.DecodeCursor(tok, "filterhash", 2); err != nil {
			b.Fatal(err)
		}
	}
}
