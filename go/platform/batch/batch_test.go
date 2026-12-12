package batch

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
)

func parseBody[P any](t *testing.T, s Spec[P], body string) ([]uuid.UUID, map[uuid.UUID]int64, error) {
	t.Helper()
	r := httptest.NewRequest(http.MethodPost, "/x:batchY", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	ids, versions, _, err := parse(r, s)
	return ids, versions, err
}

func codeOf(err error) string {
	if e, ok := apierr.As(err); ok {
		return e.Code
	}
	return ""
}

var noVersions = func(context.Context, pgx.Tx, []uuid.UUID) (map[uuid.UUID]int64, error) { return nil, nil }

// Gap #4 (A54, spec 5.1): a version-checked action (Spec.Versions or Spec.Versioned) only takes items
// [{id, version}]; ids, filter or an item without version is 428 for the whole request; malformed items are 422.
// An action without versions keeps ids and refuses items.
func TestM_4_ParseItems(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	versioned := Spec[None]{Versions: noVersions}
	for name, tc := range map[string]struct {
		spec Spec[None]
		body string
		code string
	}{
		"ids on versioned":         {versioned, `{"ids":["` + a.String() + `"]}`, apierr.CodeIfMatchRequired},
		"filter on versioned":      {versioned, `{"filter":{"q":"x"}}`, apierr.CodeIfMatchRequired},
		"ids on Versioned":         {Spec[None]{Versioned: true}, `{"ids":["` + a.String() + `"]}`, apierr.CodeIfMatchRequired},
		"missing version":          {versioned, `{"items":[{"id":"` + a.String() + `","version":2},{"id":"` + b.String() + `"}]}`, apierr.CodeIfMatchRequired},
		"duplicate":                {versioned, `{"items":[{"id":"` + a.String() + `","version":2},{"id":"` + a.String() + `","version":2}]}`, apierr.CodeValidationFailed},
		"version 0":                {versioned, `{"items":[{"id":"` + a.String() + `","version":0}]}`, apierr.CodeValidationFailed},
		"bad id":                   {versioned, `{"items":[{"id":"nope","version":1}]}`, apierr.CodeValidationFailed},
		"unknown item field":       {versioned, `{"items":[{"id":"` + a.String() + `","version":1,"etag":"x"}]}`, apierr.CodeValidationFailed},
		"empty items":              {versioned, `{"items":[]}`, apierr.CodeValidationFailed},
		"nothing":                  {versioned, `{}`, apierr.CodeValidationFailed},
		"items and ids":            {versioned, `{"items":[],"ids":[]}`, apierr.CodeValidationFailed},
		"items on unversioned":     {Spec[None]{}, `{"items":[{"id":"` + a.String() + `","version":1}]}`, apierr.CodeValidationFailed},
		"filter not enabled (ids)": {Spec[None]{}, `{"filter":{"q":"x"}}`, apierr.CodeValidationFailed},
	} {
		if _, _, err := parseBody(t, tc.spec, tc.body); codeOf(err) != tc.code {
			t.Errorf("%s: %v, want %s", name, err, tc.code)
		}
	}

	ids, versions, err := parseBody(t, versioned, `{"items":[{"id":"`+b.String()+`","version":7},{"id":"`+a.String()+`","version":3}]}`)
	if err != nil || len(ids) != 2 || versions[a] != 3 || versions[b] != 7 || strings.Compare(ids[0].String(), ids[1].String()) > 0 {
		t.Fatalf("items: %v %v %v", ids, versions, err)
	}
	if ids, versions, err := parseBody(t, Spec[None]{}, `{"ids":["`+a.String()+`"]}`); err != nil || len(ids) != 1 || versions != nil {
		t.Fatalf("ids on an unversioned action: %v %v %v", ids, versions, err)
	}
	many := make([]string, 201)
	for i := range many {
		many[i] = `{"id":"` + uuid.NewString() + `","version":1}`
	}
	if _, _, err := parseBody(t, versioned, `{"items":[`+strings.Join(many, ",")+`]}`); codeOf(err) != apierr.CodeBatchTooLarge {
		t.Fatalf("cap: %v", err)
	}
}

// CheckVersion: outside a batch it is a no-op; inside, a different version is etag_mismatch (mapped to the per-object
// code etag_mismatch) and the call is recorded so a Versioned Apply that skips it is caught.
func TestM_4_CheckVersion(t *testing.T) {
	if err := CheckVersion(context.Background(), 5); err != nil {
		t.Fatal(err)
	}
	iv := &itemVersion{want: 4}
	ctx := context.WithValue(context.Background(), versionKey{}, iv)
	if err := CheckVersion(ctx, 5); codeOf(err) != apierr.CodeETagMismatch || !iv.checked {
		t.Fatalf("stale: %v checked=%v", err, iv.checked)
	}
	if err := CheckVersion(ctx, 4); err != nil {
		t.Fatal(err)
	}
}
