package audit

import (
	"encoding/json"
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
	for _, lit := range []string{"1e131072", "1e-16384", "1e99999999999999999999"} {
		if _, err := pgNumericText(lit); err == nil {
			t.Errorf("pgNumericText(%s): no error for a number PostgreSQL refuses", lit)
		}
	}
	got, err := CanonicalJSON(map[string]any{"b": 1e21, "a": []any{1e-7, int64(9007199254740993), json.Number("1e3"), json.RawMessage(`1.10`)}})
	if err != nil || string(got) != `{"a":[0.0000001,9007199254740993,1000,1.10],"b":1000000000000000000000}` {
		t.Fatalf("CanonicalJSON = %s, %v", got, err)
	}
}

// A row written before the canonical number form was hashed over the writer's text (a float64 1e21 as 1e+21). The
// legacy form is offered only when it names exactly the stored numbers: a float64 decode that rounds (2^53+1) or drops
// the scale (1.10) would let a stored number be changed to another one with the same legacy form.
func TestLegacyHashInputOnlyWhenExact(t *testing.T) {
	for stored, legacy := range map[string]string{
		`{"n": 1000000000000000000000}`: `{"n":1e+21}`,
		`{"n": 0.0000001}`:              `{"n":1e-7}`,
		`{"n": 9007199254740993}`:       "",
		`{"n": 9007199254740992}`:       "", // the legacy form equals the canonical one: nothing more to try
		`{"n": 1.10}`:                   "",
		`{"n": 1.1}`:                    "",
	} {
		inputs, ok := changesHashInputs([]byte(stored))
		if !ok {
			t.Fatalf("%s: unreadable", stored)
		}
		switch {
		case legacy == "" && len(inputs) != 1:
			t.Errorf("%s: inputs %q, want the canonical form only", stored, inputs)
		case legacy != "" && (len(inputs) != 2 || string(inputs[1]) != legacy):
			t.Errorf("%s: inputs %q, want the legacy form %s too", stored, inputs, legacy)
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
		inputs, _ := changesHashInputs([]byte(stored))
		if got, err := s.macOK(pendingRow{row: row, mac: mac, inputs: inputs}); err != nil || got != want {
			t.Errorf("MAC over %s, queued %s: ok=%v err=%v, want %v", macOver, stored, got, err, want)
		}
	}
	check(`{"n":1e-7}`, `{"n": 0.0000001}`, true)                                // legacy writer, float64
	check(`{"n":0.0000001}`, `{"n": 0.0000001}`, true)                           // canonical writer
	check(`{"n":1000000000000000000000}`, `{"n": 1000000000000000000000}`, true) // canonical writer
	check(`{"n":9007199254740992}`, `{"n": 9007199254740993}`, false)            // changed in the queue
	check(`{"n":1.1}`, `{"n": 1.10}`, false)
}
