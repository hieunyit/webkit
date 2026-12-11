package pagination

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAPI_KeysetToken(t *testing.T) {
	key := []byte("k")
	v1, v2 := "2026-01-01 00:00:00+00", "abc"
	tok := EncodeKeyset(key, "f1", []*string{&v1, &v2})
	got, err := DecodeKeyset(key, tok, "f1", 2)
	if err != nil || len(got) != 2 || *got[0] != v1 || *got[1] != v2 {
		t.Fatalf("round trip: %v %v", got, err)
	}
	if _, err := DecodeKeyset([]byte("other"), tok, "f1", 2); err == nil {
		t.Fatal("token signed with another key must be rejected")
	}
	if _, err := DecodeKeyset(key, tok, "f2", 2); err == nil {
		t.Fatal("token replayed with another filter must be rejected")
	}
	if _, err := DecodeKeyset(key, tok, "f1", 3); err == nil {
		t.Fatal("token for another sort order must be rejected")
	}
}

func TestAPI_KeysetWhere(t *testing.T) {
	cols := []SortCol{{Expr: "ts", Type: "timestamptz", Desc: true, Nullable: true}, {Expr: "id", Type: "uuid"}}
	var args []any
	add := func(v any) string { args = append(args, v); return "$" + string(rune('0'+len(args))) }
	if KeysetWhere(cols, nil, add) != "TRUE" {
		t.Fatal("empty token must not filter")
	}
	v, id := "t0", "i0"
	w := KeysetWhere(cols, []*string{&v, &id}, add)
	if !strings.Contains(w, "ts < $1::text::timestamptz") || !strings.Contains(w, "ts IS NULL") || !strings.Contains(w, "id > ") {
		t.Fatalf("unexpected predicate: %s", w)
	}
	// NULLS LAST: after a NULL key only the tie-break column remains.
	args = nil
	w = KeysetWhere(cols, []*string{nil, &id}, add)
	if strings.Contains(w, "ts <") || !strings.Contains(w, "ts IS NULL AND id >") {
		t.Fatalf("unexpected NULL predicate: %s", w)
	}
}

func TestPLT02_SetMaxPageSize(t *testing.T) {
	t.Cleanup(func() { SetMaxPageSize(MaxPageSize) })
	SetMaxPageSize(25)
	r := httptest.NewRequest("GET", "/x?page_size=100", nil)
	lim, _, _, err := KeysetParams(r, []byte("k"), "f", 1)
	if err != nil || lim != 25 {
		t.Fatalf("keyset limit=%d err=%v, want 25", lim, err)
	}
	pr, err := ParseRequest(r, MaxPageSize)
	if err != nil || pr.PageSize != 25 {
		t.Fatalf("ParseRequest size=%d err=%v, want 25", pr.PageSize, err)
	}
	SetMaxPageSize(0)   // ignored
	SetMaxPageSize(500) // ignored: above the hard ceiling
	if EffectiveMaxPageSize() != 25 {
		t.Fatalf("invalid values must be ignored, got %d", EffectiveMaxPageSize())
	}
}
