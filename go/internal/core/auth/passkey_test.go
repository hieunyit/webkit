package auth

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"testing"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/internal/platform/metrics"
)

// softKey is a minimal software authenticator (ES256, attestation "none") for https://app.example.com.
type softKey struct {
	t     *testing.T
	priv  *ecdsa.PrivateKey
	id    []byte
	count uint32
}

func newSoftKey(t *testing.T) *softKey {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return &softKey{t: t, priv: priv, id: randBytes(16), count: 1}
}

var b64u = base64.RawURLEncoding.EncodeToString

func clientData(typ string, challenge []byte, origin string) []byte {
	b, _ := json.Marshal(map[string]any{"type": typ, "challenge": b64u(challenge), "origin": origin})
	return b
}

func (k *softKey) authData(flags byte, extra []byte) []byte {
	rp := sha256.Sum256([]byte("app.example.com"))
	out := append(rp[:], flags)
	out = binary.BigEndian.AppendUint32(out, k.count)
	return append(out, extra...)
}

func (k *softKey) attest(opts *protocol.CredentialCreation, origin string) []byte {
	pub, err := k.priv.PublicKey.Bytes() // 0x04 || X || Y
	if err != nil {
		k.t.Fatal(err)
	}
	cred := append(make([]byte, 16), 0, byte(len(k.id))) // aaguid, id length
	cred = append(cred, k.id...)
	cred = append(cred, 0xa5, 0x01, 0x02, 0x03, 0x26, 0x20, 0x01, 0x21, 0x58, 0x20) // COSE: EC2, ES256, P-256, x
	cred = append(cred, pub[1:33]...)
	cred = append(append(cred, 0x22, 0x58, 0x20), pub[33:]...)
	ad := k.authData(0x45, cred) // user present, user verified, attested credential data
	obj := append([]byte{0xa3, 0x63}, "fmt\x64none\x67attStmt\xa0\x68authData\x59"...)
	obj = append(binary.BigEndian.AppendUint16(obj, uint16(len(ad))), ad...)
	b, _ := json.Marshal(map[string]any{"id": b64u(k.id), "rawId": b64u(k.id), "type": "public-key", "response": map[string]any{
		"clientDataJSON": b64u(clientData("webauthn.create", opts.Response.Challenge, origin)), "attestationObject": b64u(obj)}})
	return b
}

func (k *softKey) assert(challenge []byte, user uuid.UUID, origin string) []byte {
	cd := clientData("webauthn.get", challenge, origin)
	ad := k.authData(0x05, nil)
	h := sha256.Sum256(cd)
	sum := sha256.Sum256(append(append([]byte{}, ad...), h[:]...))
	sig, err := ecdsa.SignASN1(rand.Reader, k.priv, sum[:])
	if err != nil {
		k.t.Fatal(err)
	}
	b, _ := json.Marshal(map[string]any{"id": b64u(k.id), "rawId": b64u(k.id), "type": "public-key", "response": map[string]any{
		"clientDataJSON": b64u(cd), "authenticatorData": b64u(ad), "signature": b64u(sig), "userHandle": b64u(user[:])}})
	return b
}

// AUTH-17: register a passkey, sign in with it as the second factor, and everything that must be refused: a wrong
// origin, another key, a replayed or foreign challenge, a cloned key.
func TestSTAB_PasskeyRegisterAndSignIn(t *testing.T) {
	f := newFixture(t)
	f.s.Cfg.WebAuthn = true
	s, err := NewService(f.pool, f.s.Tx, f.s.Cfg, f.s.Log)
	if err != nil {
		t.Fatal(err)
	}
	s.Clock, s.Mailer = f.s.Clock, f
	const origin = "https://app.example.com"
	u := f.user(t, "passkey@example.com", "active")
	key := newSoftKey(t)

	if _, _, err := s.BeginWebAuthnLogin(f.ctx, u); err == nil {
		t.Fatal("sign-in challenge for a user without a passkey")
	}
	fid, opts, sd, err := s.BeginWebAuthnRegistration(f.ctx, u, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.FinishWebAuthnRegistration(f.ctx, u, fid, sd, key.attest(opts, "https://evil.example.com")); err == nil {
		t.Fatal("registered from another origin")
	}
	if ok, _ := s.HasConfirmedFactor(f.ctx, u); ok {
		t.Fatal("an unfinished registration counts as a factor")
	}
	other := f.user(t, "passkey-other@example.com", "active")
	foreign, _, _, err := s.BeginWebAuthnRegistration(f.ctx, other, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.FinishWebAuthnRegistration(f.ctx, u, foreign, sd, key.attest(opts, origin)); errCode(err) != "not_found" {
		t.Fatalf("another user's factor: %v", err)
	}
	if err := s.FinishWebAuthnRegistration(f.ctx, u, fid, sd, key.attest(opts, origin)); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.HasConfirmedFactor(f.ctx, u); !ok || err != nil {
		t.Fatalf("factor not confirmed: %v", err)
	}
	if _, again, _, err := s.BeginWebAuthnRegistration(f.ctx, u, "x"); err != nil || len(again.Response.CredentialExcludeList) != 1 {
		t.Fatalf("a registered key must be excluded from the next registration: %v", err)
	}

	// step signs in with the password, asks for a challenge and answers it with what answer builds.
	var lastChallenge []byte
	step := func(answer func(challenge []byte) []byte) (*Session, error) {
		t.Helper()
		raw, sess, err := s.Login(f.ctx, "passkey@example.com", goodPW, ReqMeta{IP: "10.0.0.1"})
		if err != nil || sess.State != StatePendingMFA {
			t.Fatalf("login: %+v %v", sess, err)
		}
		o, err := s.StartWebAuthnChallenge(f.ctx, sess)
		if err != nil {
			t.Fatal(err)
		}
		if sess, err = s.LookupSession(f.ctx, raw, false); err != nil {
			t.Fatal(err)
		}
		lastChallenge = o.(*protocol.CredentialAssertion).Response.Challenge
		_, out, err := s.VerifyMFA(f.ctx, sess, MFAInput{WebAuthn: answer(lastChallenge)}, ReqMeta{IP: "10.0.0.1"})
		return out, err
	}
	good := func(c []byte) []byte { key.count++; return key.assert(c, u, origin) }

	out, err := step(good)
	if err != nil || out.State != StateActive {
		t.Fatalf("passkey sign-in: %+v %v", out, err)
	}
	old := lastChallenge
	stranger := newSoftKey(t)
	stranger.id = key.id // same credential id, another private key
	for name, answer := range map[string]func([]byte) []byte{
		"old challenge": func([]byte) []byte { return good(old) },
		"wrong origin":  func(c []byte) []byte { key.count++; return key.assert(c, u, "https://evil.example.com") },
		"another key":   func(c []byte) []byte { stranger.count = key.count + 1; return stranger.assert(c, u, origin) },
		"garbage":       func([]byte) []byte { return []byte(`{"id":"x"}`) },
		"cloned key":    func(c []byte) []byte { key.count = 1; a := key.assert(c, u, origin); key.count = 100; return a },
	} {
		if out, err := step(answer); err == nil {
			t.Fatalf("%s accepted: %+v", name, out)
		}
		f.exec(t, `DELETE FROM core.auth_throttle`)
	}
	if _, err := step(good); err != nil {
		t.Fatalf("the real key stopped working: %v", err)
	}
}

// B7-N10: a stored passkey that no longer decodes is unusable (fail closed) but logged and counted as stored.decode,
// not dropped silently.
func TestB7N10_DamagedPasskeyIsCounted(t *testing.T) {
	f := newFixture(t)
	f.s.Cfg.WebAuthn = true
	s, err := NewService(f.pool, f.s.Tx, f.s.Cfg, f.s.Log)
	if err != nil {
		t.Fatal(err)
	}
	s.Clock, s.Mailer = f.s.Clock, f
	u := f.user(t, "passkey-damaged@example.com", "active")
	key := newSoftKey(t)
	fid, opts, sd, err := s.BeginWebAuthnRegistration(f.ctx, u, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.FinishWebAuthnRegistration(f.ctx, u, fid, sd, key.attest(opts, "https://app.example.com")); err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE core.webauthn_credentials SET credential='"damaged"'::jsonb WHERE factor_id=$1`, fid)
	before := bestEffortCount(t, metrics.OpStoredDecode)
	if _, _, err := s.BeginWebAuthnLogin(f.ctx, u); err == nil {
		t.Fatal("sign-in challenge from a damaged passkey")
	}
	if d := bestEffortCount(t, metrics.OpStoredDecode) - before; d != 1 {
		t.Fatalf("stored.decode delta %v, want 1", d)
	}
}
