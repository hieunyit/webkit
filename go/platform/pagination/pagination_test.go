package pagination

import (
	"bytes"
	"net/http/httptest"
	"testing"

	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/internal/platform/keys"
)

func newCodec(ring *keys.Keyring) *signedCodec { return &signedCodec{ring: ring} }

func TestPLT02_ParseRequestClamping(t *testing.T) {
	r := httptest.NewRequest("GET", "/api/v1/items", nil)
	req, err := ParseRequest(r, 200)
	if err != nil || req.PageSize != 50 {
		t.Fatalf("default: %+v %v", req, err)
	}

	// page_size > 200 silently clamped to 200 (spec 4)
	r = httptest.NewRequest("GET", "/api/v1/items?page_size=999&include_total=true&fields=id,name&expand=owner", nil)
	req, err = ParseRequest(r, 200)
	if err != nil || req.PageSize != 200 || !req.IncludeTotal || len(req.Fields) != 2 || len(req.Expand) != 1 {
		t.Fatalf("clamped: %+v %v", req, err)
	}

	// negative / invalid -> 400
	r = httptest.NewRequest("GET", "/api/v1/items?page_size=0", nil)
	if _, err := ParseRequest(r, 200); apierr.From(err).Status != 400 {
		t.Fatalf("expected 400, got %v", err)
	}
}

func TestPLT02_TokenSignVerifyAndOPS06Rotation(t *testing.T) {
	k1 := bytes.Repeat([]byte{0x11}, 32)
	k2 := bytes.Repeat([]byte{0x22}, 32)

	ringV1, err := keys.NewFromMap(map[int][]byte{1: k1})
	if err != nil {
		t.Fatal(err)
	}
	codecV1 := newCodec(ringV1)
	tokV1, err := codecV1.Encode(signedCursor{Keys: []any{"2026-12-10T00:00:00Z"}, ID: "0193b5c2-0000-7000-8000-000000000001", FilterHash: "abc123"})
	if err != nil {
		t.Fatal(err)
	}

	// Rotate keys: v2 is current, v1 still accepted for verification (OPS-06)
	ringV2, err := keys.NewFromMap(map[int][]byte{1: k1, 2: k2})
	if err != nil {
		t.Fatal(err)
	}
	codecV2 := newCodec(ringV2)
	cur, err := codecV2.Decode(tokV1, "abc123")
	if err != nil || cur.ID != "0193b5c2-0000-7000-8000-000000000001" {
		t.Fatalf("rotated decode failed: %+v %v", cur, err)
	}

	// New token signed with v2
	tokV2, err := codecV2.Encode(cur)
	if err != nil || tokV2[:2] != "2." {
		t.Fatalf("expected v2 prefix, got %q %v", tokV2, err)
	}

	// Filter mismatch -> 400 invalid_request
	if _, err := codecV2.Decode(tokV1, "different-filter"); apierr.From(err).Code != apierr.CodeInvalidRequest {
		t.Fatalf("expected invalid_request on filter mismatch, got %v", err)
	}

	// Tampered token -> 400 invalid_request
	tampered := tokV2[:len(tokV2)-2] + "XX"
	if _, err := codecV2.Decode(tampered, "abc123"); apierr.From(err).Code != apierr.CodeInvalidRequest {
		t.Fatalf("expected invalid_request on tamper, got %v", err)
	}
}
