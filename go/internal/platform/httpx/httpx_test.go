package httpx

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
)

func TestSEC20_DecodeLimits(t *testing.T) {
	// Wrong content-type -> 415
	r := httptest.NewRequest("POST", "/x", strings.NewReader(`{"a":1}`))
	r.Header.Set("Content-Type", "text/plain")
	var out map[string]any
	if err := Decode(r, &out); apierr.From(err).Status != 415 {
		t.Fatalf("expected 415, got %v", err)
	}

	// Oversized body > 1MB -> 413
	big := `{"a":"` + strings.Repeat("x", MaxBody) + `"}`
	r = httptest.NewRequest("POST", "/x", strings.NewReader(big))
	r.Header.Set("Content-Type", "application/json")
	if err := Decode(r, &out); apierr.From(err).Status != 413 {
		t.Fatalf("expected 413, got %v", err)
	}

	// Depth > 20 -> 400
	deep := strings.Repeat(`{"a":`, 21) + `1` + strings.Repeat(`}`, 21)
	r = httptest.NewRequest("POST", "/x", strings.NewReader(deep))
	r.Header.Set("Content-Type", "application/json")
	if err := Decode(r, &out); apierr.From(err).Status != 400 {
		t.Fatalf("expected 400 for depth > 20, got %v", err)
	}

	// Array > 200 -> 400
	var arr bytes.Buffer
	arr.WriteString(`{"items":[`)
	for i := 0; i < 201; i++ {
		if i > 0 {
			arr.WriteByte(',')
		}
		arr.WriteString(`1`)
	}
	arr.WriteString(`]}`)
	r = httptest.NewRequest("POST", "/x", bytes.NewReader(arr.Bytes()))
	r.Header.Set("Content-Type", "application/json")
	if err := Decode(r, &out); apierr.From(err).Status != 400 {
		t.Fatalf("expected 400 for array > 200, got %v", err)
	}

	// Unknown field -> 422 unknown_field with a JSON pointer (spec 1.3)
	type payload struct {
		Name string `json:"name"`
	}
	var p payload
	r = httptest.NewRequest("PATCH", "/x", strings.NewReader(`{"name":"ok","extra":1}`))
	r.Header.Set("Content-Type", "application/merge-patch+json")
	if e := apierr.From(DecodeMergePatch(r, &p)); e.Status != 422 || len(e.Fields) != 1 || e.Fields[0].Code != apierr.FieldUnknownField || e.Fields[0].Pointer != "/extra" {
		t.Fatalf("expected 422 unknown_field /extra, got %+v", e)
	}

	// Valid merge patch
	r = httptest.NewRequest("PATCH", "/x", strings.NewReader(`{"name":"ok"}`))
	r.Header.Set("Content-Type", "application/merge-patch+json; charset=utf-8")
	if err := DecodeMergePatch(r, &p); err != nil || p.Name != "ok" {
		t.Fatalf("merge patch failed: %v %+v", err, p)
	}
}

func TestSEC08_ValidateURLAndLabels(t *testing.T) {
	if err := ValidateURL("https://example.com/a?b=1"); err != nil {
		t.Fatalf("valid https failed: %v", err)
	}
	for _, bad := range []string{"javascript:alert(1)", "data:text/html,hi", "ftp://a.b", "https://a.b/" + strings.Repeat("x", 2050)} {
		if err := ValidateURL(bad); err == nil {
			t.Fatalf("expected rejection for %q", bad)
		}
	}
	if err := ValidateLabels(map[string]string{"env.region-1": "hn"}); err != nil {
		t.Fatalf("valid label failed: %v", err)
	}
	if err := ValidateLabels(map[string]string{"BAD KEY": "v"}); err == nil {
		t.Fatal("expected invalid label key error")
	}
}

// O1 C: merge-patch+json is for PATCH only; POST/PUT bodies decoded with DecodeMergePatch are plain JSON (415).
func TestO_C_MergePatchOnlyOnPatch(t *testing.T) {
	var v struct {
		Name string `json:"name"`
	}
	for _, c := range []struct {
		method, ct string
		ok         bool
	}{
		{"PATCH", "application/merge-patch+json", true},
		{"POST", "application/merge-patch+json", false},
		{"PUT", "application/merge-patch+json", false},
		{"POST", "application/json", true},
	} {
		r := httptest.NewRequest(c.method, "/x", strings.NewReader(`{"name":"a"}`))
		r.Header.Set("Content-Type", c.ct)
		err := DecodeMergePatch(r, &v)
		if (err == nil) != c.ok {
			t.Fatalf("%s %s: %v", c.method, c.ct, err)
		}
		if err != nil && !apierr.HasCode(err, apierr.CodeUnsupportedMediaType) {
			t.Fatalf("%s %s: %v want 415", c.method, c.ct, err)
		}
	}
}

// O1 C: the bulk-action decoder is the shared one (415, depth) without the per-array cap.
func TestO_C_DecodeBatch(t *testing.T) {
	var raw map[string]json.RawMessage
	r := httptest.NewRequest("POST", "/x:batchY", strings.NewReader(`{"ids":[]}`))
	r.Header.Set("Content-Type", "text/plain")
	if err := DecodeBatch(r, &raw); !apierr.HasCode(err, apierr.CodeUnsupportedMediaType) {
		t.Fatalf("content type: %v", err)
	}
	deep := strings.Repeat(`{"a":`, MaxJSONDepth+1) + "1" + strings.Repeat("}", MaxJSONDepth+1)
	r = httptest.NewRequest("POST", "/x:batchY", strings.NewReader(deep))
	r.Header.Set("Content-Type", "application/json")
	if err := DecodeBatch(r, &raw); !apierr.HasCode(err, apierr.CodeInvalidRequest) {
		t.Fatalf("depth: %v", err)
	}
	ids := make([]string, MaxArrayLen+5)
	for i := range ids {
		ids[i] = `"x"`
	}
	r = httptest.NewRequest("POST", "/x:batchY", strings.NewReader(`{"ids":[`+strings.Join(ids, ",")+`]}`))
	r.Header.Set("Content-Type", "application/json")
	if err := DecodeBatch(r, &raw); err != nil {
		t.Fatalf("no array cap: %v", err)
	}
}
