package audit

import (
	"testing"
	"time"

	"github.com/hieunyit/webkit/go/internal/core/audit/store"
)

// TestCQ05_VerifyUnreadableChanges: stored changes that cannot be decoded are a mismatch, even when the recorded hash
// is the one of an empty value.
func TestCQ05_VerifyUnreadableChanges(t *testing.T) {
	canon, err := CanonicalJSON(nil)
	if err != nil {
		t.Fatal(err)
	}
	r := store.ChainForVerifyPageRow{Seq: 1, OccurredAt: time.Unix(0, 0).UTC(), ActorType: "user", Action: "a.b", Result: "success", Changes: []byte(`1e400`)}
	r.EventHash = ComputeEventHash(r.PrevHash, r.Seq, r.OccurredAt, r.ActorType, r.ActorID, r.Action, r.TargetType, r.TargetID, r.Result, canon, r.PiiDigest)
	res := &VerifyResult{Valid: true}
	(&Service{}).verifyRow(r, 2, nil, res) // Seq below the epoch: unkeyed hash
	for _, m := range res.Mismatches {
		if m.Reason == "event_hash_mismatch" {
			return
		}
	}
	t.Fatalf("unreadable changes verified: %+v", res.Mismatches)
}
