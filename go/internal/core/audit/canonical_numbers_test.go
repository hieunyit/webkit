package audit

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/internal/core/audit/store"
)

// Numbers are hashed as PostgreSQL gives them back from jsonb (numeric::text), whatever literal the writer produced.
func TestCanonicalNumberIsPostgresNumericText(t *testing.T) {
	for lit, want := range map[string]string{
		"0": "0", "-0": "0", "-0.0": "0.0", "0e5": "0", "0.0e-3": "0.0000",
		"42": "42", "-42": "-42", "9007199254740993": "9007199254740993", "-9223372036854775808": "-9223372036854775808",
		"1.10": "1.10", "1e3": "1000", "1E2": "100", "1e+21": "1000000000000000000000", "1e-7": "0.0000001",
		"1.10e1": "11.0", "100e-2": "1.00", "1.5e-7": "0.00000015", "12.3400e-1": "1.23400", "-2.5e-3": "-0.0025",
	} {
		got, err := pgNumericText(lit)
		if err != nil || got != want {
			t.Errorf("pgNumericText(%s) = %q, %v; want %q", lit, got, err, want)
		}
	}
	for _, lit := range []string{"1e131072", "1e-16384", "1e99999999999999999999", "0e1073741824", "0e-16384"} {
		if _, err := pgNumericText(lit); err == nil {
			t.Errorf("pgNumericText(%s): no error for a number PostgreSQL refuses", lit)
		}
	}
	// PostgreSQL stores a zero with any exponent it accepts as 0.
	if got, err := pgNumericText("0e200000"); err != nil || got != "0" {
		t.Errorf("pgNumericText(0e200000) = %q, %v; want 0", got, err)
	}
	got, err := CanonicalJSON(map[string]any{"b": 1e21, "a": []any{1e-7, int64(9007199254740993), json.Number("1e3"), json.RawMessage(`1.10`)}})
	if err != nil || string(got) != `{"a":[0.0000001,9007199254740993,1000,1.10],"b":1000000000000000000000}` {
		t.Fatalf("CanonicalJSON = %s, %v", got, err)
	}
}

// A short literal cannot expand to an unbounded text: past maxNumberExpansion per number or maxDocumentExpansion per
// document, the changes are refused.
func TestCanonicalNumberExpansionIsBounded(t *testing.T) {
	for _, lit := range []string{"1e131071", "1e-2000", "0e-2000", "1.5e1100"} {
		if _, err := CanonicalJSON(json.RawMessage(lit)); !errors.Is(err, errNumberRange) {
			t.Errorf("CanonicalJSON(%s): %v, want errNumberRange", lit, err)
		}
	}
	if _, err := CanonicalJSON(map[string]any{"n": 5e-324, "m": -1.7976931348623157e308}); err != nil {
		t.Fatalf("float64 extremes refused: %v", err)
	}
	many := make([]any, maxDocumentExpansion/995+1) // "1e1000" expands by 995 bytes
	for i := range many {
		many[i] = json.Number("1e1000")
	}
	if _, err := CanonicalJSON(many[:len(many)-1]); err != nil {
		t.Fatalf("document under the bound refused: %v", err)
	}
	if _, err := CanonicalJSON(many); !errors.Is(err, errNumberRange) {
		t.Fatalf("document over the bound: %v, want errNumberRange", err)
	}
}

// A row written before the canonical number form was hashed over the writer's text (a float64 1e21 as 1e+21). The
// legacy form spells a number as a float64 only when that spelling is exact: a float64 decode that rounds (2^53+1) or
// drops the scale (1.10) keeps the stored text, so a stored number cannot be changed to another one with the same
// legacy form. Numbers of both kinds may share a document.
func TestLegacyHashInputOnlyWhenExact(t *testing.T) {
	for stored, legacy := range map[string]string{
		`{"n": 1000000000000000000000}`: `{"n":1e+21}`,
		`{"n": 0.0000001}`:              `{"n":1e-7}`,
		`{"a": 1000000000000000000000, "b": 9007199254740993, "c": 1.10, "d": [0.0000001, 1000000000000000000000.0]}`: `{"a":1e+21,"b":9007199254740993,"c":1.10,"d":[1e-7,1000000000000000000000.0]}`,
		`{"n": 9007199254740993}`:         "",
		`{"n": 9007199254740992}`:         "", // the legacy form equals the canonical one: nothing more to try
		`{"n": 1.10}`:                     "",
		`{"n": 1.1}`:                      "",
		`{"n": 1000000000000000000000.0}`: "",
	} {
		canon, ok := canonicalChanges([]byte(stored))
		if !ok {
			t.Fatalf("%s: unreadable", stored)
		}
		got, ok := legacyChanges([]byte(stored), canon)
		switch {
		case legacy == "" && ok:
			t.Errorf("%s: legacy form %s, want none", stored, got)
		case legacy != "" && string(got) != legacy:
			t.Errorf("%s: legacy form %s (%v), want %s", stored, got, ok, legacy)
		}
	}
}

// A plugin entry queued with a MAC over the writer's own text (before the canonical number form, or by a pod of the
// previous release during an upgrade) is not taken for a forgery; a changed number still is.
func TestQueuedEntryMACAcrossNumberForms(t *testing.T) {
	key := []byte("0123456789abcdef0123456789abcdef")
	s := &Service{HMACKey: key}
	row := store.AppendChainedEventParams{ID: uuid.New(), Module: "inv", OccurredAt: time.Unix(1, 0).UTC(), ActorType: "user",
		Action: "inv.item.note", Result: ResultSuccess}
	check := func(macOver, stored string, want bool) {
		t.Helper()
		mac, err := entryMAC(key, row, []byte(macOver), false)
		if err != nil {
			t.Fatal(err)
		}
		p := pendingRow{row: row, mac: mac, stored: []byte(stored)}
		p.row.Changes, p.readable = canonicalChanges(p.stored)
		if got, err := s.macOK(p); err != nil || got != want {
			t.Errorf("MAC over %s, queued %s: ok=%v err=%v, want %v", macOver, stored, got, err, want)
		}
	}
	check(`{"n":1e-7}`, `{"n": 0.0000001}`, true)                                                           // legacy writer, float64
	check(`{"a":1e+21,"b":9007199254740993}`, `{"a": 1000000000000000000000, "b": 9007199254740993}`, true) // legacy, mixed
	check(`{"n":0.0000001}`, `{"n": 0.0000001}`, true)                                                      // canonical writer
	check(`{"n":1000000000000000000000}`, `{"n": 1000000000000000000000}`, true)                            // canonical writer
	check(`{"n":9007199254740992}`, `{"n": 9007199254740993}`, false)                                       // changed in the queue
	check(`{"n":1e+21}`, `{"n": 1000000000000000000001}`, false)
	check(`{"n":1.1}`, `{"n": 1.10}`, false)
}
