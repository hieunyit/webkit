package auth

import (
	"bytes"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// The sampler drops every byte >= 248 (31*8): only values below it map onto the 31 symbols without bias.
func TestRecoverySamplerRejectsHighBytes(t *testing.T) {
	calls := 0
	src := func(n int) []byte {
		calls++
		if calls == 1 { // 248..255 must all be dropped; 0, 31, 247 map to a, a, 9 (247 % 31 = 30)
			return []byte{248, 0, 255, 31, 250, 247}[:min(n, 6)]
		}
		b := make([]byte, n)
		for i := range b {
			b[i] = 249
		}
		if calls == 2 {
			b[0] = 1 // -> b
		}
		return b
	}
	got := string(sampleRecovery(4, src))
	if got != "aa9b" {
		t.Fatalf("sampler output %q, want aa9b (bytes >= 248 rejected)", got)
	}
	for v := 0; v < 256; v++ {
		out := sampleRecovery(1, func(n int) []byte {
			b := bytes.Repeat([]byte{byte(v)}, n)
			if v >= recoveryReject {
				b[n-1] = 5
			}
			return b
		})
		if v < recoveryReject && out[0] != recoveryAlphabet[v%31] {
			t.Fatalf("byte %d -> %q", v, out)
		}
		if v >= recoveryReject && out[0] != recoveryAlphabet[5] {
			t.Fatalf("byte %d was not rejected: %q", v, out)
		}
	}
	if len(recoveryAlphabet) != 31 || recoveryReject != 31*8 {
		t.Fatal("alphabet/reject bound out of sync")
	}
}

func recoveryRows(t *testing.T, f *fixture, id uuid.UUID) [][]byte {
	rows, err := f.pool.Query(f.ctx, `SELECT code_hash FROM core.recovery_codes WHERE user_id=$1`, id)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out [][]byte
	for rows.Next() {
		var h []byte
		if err := rows.Scan(&h); err != nil {
			t.Fatal(err)
		}
		out = append(out, h)
	}
	return out
}

// New codes are stored as a keyed MAC bound to the user, never as the bare sha256 a DB dump could brute-force.
func TestRecoveryCodesStoredKeyed(t *testing.T) {
	f := newFixture(t)
	id := f.user(t, "rk@x.vn", "active")
	other := f.user(t, "rk2@x.vn", "active")
	codes, err := f.s.GenerateRecoveryCodes(f.ctx, f.pool, id)
	if err != nil || len(codes) != 10 {
		t.Fatalf("generate: %v %d", err, len(codes))
	}
	stored := recoveryRows(t, f, id)
	key := f.s.Cfg.TOTPKeys.Key(f.s.Cfg.TOTPKeys.Current())
	for _, c := range codes {
		if len(c) != 11 || c[5] != '-' || strings.Trim(strings.Replace(c, "-", "", 1), recoveryAlphabet) != "" {
			t.Fatalf("bad code shape %q", c)
		}
		var keyed, legacy bool
		for _, h := range stored {
			keyed = keyed || bytes.Equal(h, recoveryMAC(key, id, c))
			legacy = legacy || bytes.Equal(h, sha([]byte(normRecovery(c))))
		}
		if !keyed || legacy {
			t.Fatalf("code %q: keyed=%v legacy=%v", c, keyed, legacy)
		}
	}
	// bound to the user: another account cannot spend it
	if ok, err := f.s.VerifyRecovery(f.ctx, other, codes[0]); err != nil || ok {
		t.Fatalf("other user accepted the code: %v %v", ok, err)
	}
	if ok, err := f.s.VerifyRecovery(f.ctx, id, " "+strings.ToUpper(codes[0])+" "); err != nil || !ok {
		t.Fatalf("keyed code refused: %v %v", ok, err)
	}
	if ok, err := f.s.VerifyRecovery(f.ctx, id, codes[0]); err != nil || ok {
		t.Fatalf("keyed code reused: %v %v", ok, err)
	}
}

// Codes generated before the MAC (unkeyed sha256 rows) keep working, once each.
func TestRecoveryLegacySHA256StillAcceptedOnce(t *testing.T) {
	f := newFixture(t)
	id := f.user(t, "rl@x.vn", "active")
	const code = "abcde-fghjk"
	if _, err := f.pool.Exec(f.ctx, `INSERT INTO core.recovery_codes(user_id,code_hash) VALUES($1,$2)`, id, sha([]byte(normRecovery(code)))); err != nil {
		t.Fatal(err)
	}
	if ok, err := f.s.VerifyRecovery(f.ctx, id, "ABCDE FGHJK"); err != nil || !ok {
		t.Fatalf("legacy code refused: %v %v", ok, err)
	}
	if ok, err := f.s.VerifyRecovery(f.ctx, id, code); err != nil || ok {
		t.Fatalf("legacy code reused: %v %v", ok, err)
	}
	var used int
	f.pool.QueryRow(f.ctx, `SELECT count(*) FROM core.recovery_codes WHERE user_id=$1 AND used_at IS NOT NULL`, id).Scan(&used)
	if used != 1 {
		t.Fatalf("want 1 used row, got %d", used)
	}
}

// Rotation: after a new key version is added, codes MAC'd under the old one (still in the keyring) are accepted;
// new codes use the current version.
func TestRecoveryCodesSurviveKeyRotation(t *testing.T) {
	f := newFixture(t)
	id := f.user(t, "rr@x.vn", "active")
	codes, err := f.s.GenerateRecoveryCodes(f.ctx, f.pool, id)
	if err != nil {
		t.Fatal(err)
	}
	rotated, err := ParseKeyring("1:AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8=,2:ICEiIyQlJicoKSorLC0uLzAxMjM0NTY3ODk6Ozw9Pj8=")
	if err != nil {
		t.Fatal(err)
	}
	f.s.Cfg.TOTPKeys = rotated
	if ok, err := f.s.VerifyRecovery(f.ctx, id, codes[1]); err != nil || !ok {
		t.Fatalf("code under the old key version refused after rotation: %v %v", ok, err)
	}
	fresh, err := f.s.GenerateRecoveryCodes(f.ctx, f.pool, id)
	if err != nil {
		t.Fatal(err)
	}
	want := recoveryMAC(rotated.Key(2), id, fresh[0])
	found := false
	for _, h := range recoveryRows(t, f, id) {
		found = found || bytes.Equal(h, want)
	}
	if !found {
		t.Fatal("new codes must be MAC'd under the current key version")
	}
	if ok, err := f.s.VerifyRecovery(f.ctx, id, codes[2]); err != nil || ok {
		t.Fatalf("regenerate must void old codes: %v %v", ok, err)
	}
	if ok, err := f.s.VerifyRecovery(f.ctx, id, fresh[0]); err != nil || !ok {
		t.Fatalf("fresh code refused: %v %v", ok, err)
	}
}
