package query

import (
	"fmt"
	"net/url"
	"strings"
	"testing"

	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
)

func testSchema() Schema {
	return Schema{
		Fields: map[string]FieldSpec{
			"status":   {Column: "a.status", Kind: KindString, Enum: []string{"active", "locked", "archived"}},
			"port":     {Column: "a.port", Kind: KindInt},
			"managed":  {Column: "a.managed", Kind: KindBool},
			"owner_id": {Column: "a.owner_id", Kind: KindUUID},
			"updated":  {Column: "a.updated_at", Kind: KindTime, TimeCol: true},
		},
		LabelColumn:     "a.labels",
		AttrsColumn:     "a.attrs",
		AttrsFilterable: map[string]bool{"engine": true, "tier": true},
		SearchColumns:   []string{"a.name", "a.hostname"},
		SortFields:      map[string]string{"updated_at": "a.updated_at", "name": "a.name"},
		DefaultSort:     []SortTerm{{Field: "updated_at", Column: "a.updated_at", Desc: true}},
		IDColumn:        "a.id",
		ScopeSQL: func(sq ScopeQuery, argIdx int) (string, []any, error) {
			if sq.Recursive {
				return fmt.Sprintf("a.scope_path <@ $%d::ltree", argIdx), []any{sq.ID.String()}, nil
			}
			return fmt.Sprintf("a.scope_id = $%d", argIdx), []any{sq.ID}, nil
		},
	}
}

func TestPLT02_FilterParserAllSyntaxes(t *testing.T) {
	s := testSchema()
	q, _ := url.ParseQuery(
		"status=active,locked&port=5432&managed=true" +
			"&updated_after=2026-12-01T00:00:00Z&updated_before=2026-12-10T00:00:00Z" +
			"&label=region:hn&label=sla:gold&label=critical" +
			"&attrs.engine=postgresql" +
			"&scope=inventory.environment:0193b5c2-0000-7000-8000-000000000001&recursive=false" +
			"&q=10.10_20%25&order_by=-updated_at,name",
	)
	res, err := s.Parse(q, 2)
	if err != nil {
		t.Fatalf("parse failed: %v", err)
	}
	if res.OrderBySQL != "a.updated_at DESC, a.name ASC, a.id ASC" {
		t.Fatalf("order_by = %q", res.OrderBySQL)
	}
	if res.Scope == nil || res.Scope.Module != "inventory" || res.Scope.Type != "environment" || res.Scope.Recursive {
		t.Fatalf("scope = %+v", res.Scope)
	}
	for _, want := range []string{
		"a.status = ANY($",
		"a.port = $",
		"a.managed = $",
		"a.updated_at >= $",
		"a.updated_at < $",
		"(a.labels->>$",
		"(a.labels ? $",
		"(a.attrs->>$",
		"(a.scope_id = $",
		"a.name ILIKE $",
	} {
		if !strings.Contains(res.WhereSQL, want) {
			t.Errorf("WHERE missing %q in %q", want, res.WhereSQL)
		}
	}
	if res.NextArg != 2+len(res.Args) {
		t.Fatalf("NextArg mismatch: %d vs 2+%d", res.NextArg, len(res.Args))
	}
	// Verify LIKE special characters were escaped in the bound arg.
	foundEscaped := false
	for _, a := range res.Args {
		if str, ok := a.(string); ok && str == `%10.10\_20\%%` {
			foundEscaped = true
		}
	}
	if !foundEscaped {
		t.Fatalf("expected escaped LIKE arg, got %#v", res.Args)
	}
}

func TestPLT02_FilterParserSecurityAndValidation(t *testing.T) {
	s := testSchema()
	badQueries := []struct {
		name string
		vals url.Values
	}{
		{"unknown_field_sqli", url.Values{"status;DROP TABLE users": {"active"}}},
		{"unknown_field_encoded", mustParseQuery(t, "status%3BDROP%20TABLE%20users=active")},
		{"invalid_enum", mustParseQuery(t, "status=hacked")},
		{"bad_int", mustParseQuery(t, "port=abc")},
		{"bad_time", mustParseQuery(t, "updated_after=not-a-date")},
		{"non_filterable_attr", mustParseQuery(t, "attrs.password=123")},
		{"bad_label_key", mustParseQuery(t, "label=DROP+TABLE:x")},
		{"q_too_short", mustParseQuery(t, "q=a")},
		{"bad_scope", mustParseQuery(t, "scope=badformat")},
		{"bad_order_by_sqli", url.Values{"order_by": {"name;DROP TABLE users"}}},
	}
	for _, tc := range badQueries {
		t.Run(tc.name, func(t *testing.T) {
			_, err := s.Parse(tc.vals, 1)
			if err == nil {
				t.Fatalf("expected invalid_request for %s, got nil", tc.name)
			}
			if apierr.From(err).Code != apierr.CodeInvalidRequest {
				t.Fatalf("expected invalid_request for %s, got %v", tc.name, err)
			}
		})
	}
}

func mustParseQuery(t *testing.T, raw string) url.Values {
	t.Helper()
	q, err := url.ParseQuery(raw)
	if err != nil {
		t.Fatalf("parse query %q: %v", raw, err)
	}
	return q
}

func TestPLT02_KeysetConditionMixedDirections(t *testing.T) {
	s := testSchema()
	res, err := s.Parse(mustParseQuery(t, "order_by=-updated_at,name"), 1)
	if err != nil {
		t.Fatal(err)
	}
	sql, args, next, err := KeysetCondition(res.Sorts, []any{"2026-12-10T00:00:00Z", "alpha", "0193b5c2-0000-7000-8000-000000000001"}, 3)
	if err != nil {
		t.Fatalf("KeysetCondition: %v", err)
	}
	want := "(a.updated_at <= $3 AND ((a.updated_at < $3) OR (a.updated_at = $3 AND a.name > $4) OR (a.updated_at = $3 AND a.name = $4 AND a.id > $5)))"
	if sql != want || len(args) != 3 || next != 6 {
		t.Fatalf("got sql=%q args=%v next=%d", sql, args, next)
	}
	if _, _, _, err := KeysetCondition(res.Sorts, []any{"only-one"}, 1); err == nil {
		t.Fatal("expected error on cursor length mismatch")
	}
}

func TestPLT02_FilterChecksumStability(t *testing.T) {
	s := testSchema()
	q1, _ := url.ParseQuery("status=active&label=b:2&label=a:1&order_by=name")
	q2, _ := url.ParseQuery("order_by=name&label=a:1&status=active&label=b:2")
	q3, _ := url.ParseQuery("status=locked&label=a:1&label=b:2&order_by=name")

	r1, err := s.Parse(q1, 1)
	if err != nil {
		t.Fatal(err)
	}
	r2, err := s.Parse(q2, 1)
	if err != nil {
		t.Fatal(err)
	}
	r3, err := s.Parse(q3, 1)
	if err != nil {
		t.Fatal(err)
	}
	if r1.FilterChecksum != r2.FilterChecksum {
		t.Fatalf("checksum should be order-independent: %s != %s", r1.FilterChecksum, r2.FilterChecksum)
	}
	if r1.FilterChecksum == r3.FilterChecksum {
		t.Fatal("checksum must change when filter value changes")
	}
}
