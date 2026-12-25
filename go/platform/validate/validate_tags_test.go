package validate

import (
	"net/http/httptest"
	"strings"
	"testing"

	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
)

type l4Body struct {
	Name   string             `json:"name" validate:"trim,runes=1..5"`
	Title  *string            `json:"title" validate:"trim,required,runes=..3" code:"invalid_format" msg:"Title 1-3"`
	Kind   string             `json:"kind" validate:"oneof=a|b"`
	Note   *string            `json:"note" validate:"trim,runes=2.."`
	Labels map[string]*string `json:"labels" validate:"labels"`
	Free   string             `json:"free"`
}

func codes(errs []apierr.FieldError) string {
	var s []string
	for _, e := range errs {
		s = append(s, e.Pointer+"="+e.Code)
	}
	return strings.Join(s, " ")
}

func ptr(s string) *string { return &s }

// L4: tag rules, trim in place, code/msg overrides, nil pointers skipped, labels per key, Columns for imports.
func TestL4_ValidateRules(t *testing.T) {
	b := l4Body{Name: "  abc ", Title: ptr(" x "), Kind: "a"}
	if errs := Fields(&b); len(errs) != 0 || b.Name != "abc" || *b.Title != "x" {
		t.Fatalf("valid body: %v %+v", errs, b)
	}
	bad := "Bad Key"
	b = l4Body{Name: "   ", Title: ptr("toolong"), Kind: "c", Note: ptr("x"), Labels: map[string]*string{bad: ptr("v"), "gone": nil}}
	errs := Fields(&b)
	if got := codes(errs); got != "/name=too_short /title=invalid_format /kind=not_in_enum /note=too_short /labels/Bad Key=invalid_format" {
		t.Fatalf("codes: %s", got)
	}
	if errs[1].Message != "Title 1-3" {
		t.Fatalf("msg override: %q", errs[1].Message)
	}
	if got := codes(Fields(&l4Body{Name: "abcdef", Kind: "b"})); got != "/name=too_long /title=invalid_format" {
		t.Fatalf("required pointer + too long: %s", got)
	}
	err := Struct(&l4Body{Kind: "z"})
	if e, ok := apierr.As(err); !ok || e.Status != 422 || e.Code != apierr.CodeValidationFailed || len(e.Fields) != 3 {
		t.Fatalf("Struct: %v", err)
	}
	cols := Columns([]apierr.FieldError{apierr.Field("/name", "x", "Wrong name")})
	if cols["name"] != "Wrong name" || len(cols) != 1 {
		t.Fatalf("Columns: %v", cols)
	}
	if Columns(nil) == nil {
		t.Fatal("Columns must return a writable map")
	}
}

// L4: Decode/DecodeMergePatch keep httpx's decoding errors and add the tag checks.
func TestL4_ValidateDecode(t *testing.T) {
	r := httptest.NewRequest("POST", "/", strings.NewReader(`{"name":"","title":"a","kind":"a"}`))
	r.Header.Set("Content-Type", "application/json")
	if e, ok := apierr.As(Decode(r, &l4Body{})); !ok || e.Status != 422 {
		t.Fatalf("Decode 422: %v", e)
	}
	r = httptest.NewRequest("POST", "/", strings.NewReader(`{"nope":1}`))
	r.Header.Set("Content-Type", "application/json")
	if e, ok := apierr.As(Decode(r, &l4Body{})); !ok || len(e.Fields) != 1 || e.Fields[0].Code != apierr.FieldUnknownField {
		t.Fatalf("httpx decoding error (unknown field) must come back unchanged: %v", e)
	}
	r = httptest.NewRequest("PATCH", "/", strings.NewReader(`{"title":"ab"}`))
	r.Header.Set("Content-Type", "application/merge-patch+json")
	var p struct {
		Title *string `json:"title" validate:"trim,runes=1..3"`
		Name  *string `json:"name" validate:"trim,runes=1..3"`
	}
	if err := DecodeMergePatch(r, &p); err != nil || p.Name != nil {
		t.Fatalf("merge patch: %v", err)
	}
}

// L4: a malformed tag or a non-struct is a programming error (panic), never a silently skipped rule.
func TestL4_ValidateBadTagPanics(t *testing.T) {
	for name, v := range map[string]any{
		"unknown rule": &struct {
			A string `validate:"bogus"`
		}{},
		"runes on int": &struct {
			A int `validate:"runes=1..2"`
		}{},
		"bad bound": &struct {
			A string `validate:"runes=x..2"`
		}{},
		"not a pointer": struct{}{},
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s: expected panic", name)
				}
			}()
			Fields(v)
		}()
	}
}
