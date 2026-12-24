package sso

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"
)

// A groups claim that is not a list of strings grants nothing, not the part of it that happened to decode.
func TestGroupsClaimUnreadableYieldsNoGroups(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want []string
	}{
		{`{"groups":["a","b"]}`, []string{"a", "b"}},
		{`{}`, nil},
		{`{"groups":null}`, nil},
		{`{"groups":"a"}`, nil},
		{`{"groups":["a",5,"b"]}`, nil},
		{`{"groups":{"a":true}}`, nil},
	} {
		if got := (Claims{Raw: json.RawMessage(tc.raw)}).groups(context.Background(), "groups"); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: groups = %q, want %q", tc.raw, got, tc.want)
		}
	}
}
