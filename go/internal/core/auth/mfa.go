package auth

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/core/auth/store"
	"github.com/hieunyit/webkit/go/internal/platform/besteffort"
	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	wklog "github.com/hieunyit/webkit/go/internal/platform/log"
	"github.com/hieunyit/webkit/go/platform/db"
)

const MaxFactors = 10

type Factor struct {
	ID        uuid.UUID  `json:"id"`
	Type      string     `json:"type"`
	Label     string     `json:"label"`
	Confirmed bool       `json:"confirmed"`
	CreatedAt time.Time  `json:"created_at"`
	LastUsed  *time.Time `json:"-"`
}

func (s *Service) ListFactors(ctx context.Context, userID uuid.UUID) ([]Factor, error) {
	rows, err := s.q().FactorList(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := make([]Factor, 0, len(rows))
	for _, r := range rows {
		out = append(out, Factor{ID: r.ID, Type: r.Type, Label: r.Label, Confirmed: r.Confirmed, CreatedAt: r.CreatedAt})
	}
	return out, nil
}

func (s *Service) HasConfirmedFactor(ctx context.Context, userID uuid.UUID) (bool, error) {
	return s.q().FactorHasConfirmed(ctx, userID)
}

func (s *Service) factorCount(ctx context.Context, q dbq, userID uuid.UUID) (int, error) {
	n, err := store.New(q).FactorCount(ctx, userID)
	return int(n), err
}

// CreateTOTPFactor generates an unconfirmed TOTP factor (secret encrypted with the external key, AAD = factor id).
func (s *Service) CreateTOTPFactor(ctx context.Context, q dbq, userID uuid.UUID, email, label string) (id uuid.UUID, uri, secret string, err error) {
	if n, e := s.factorCount(ctx, q, userID); e != nil {
		return id, "", "", e
	} else if n >= MaxFactors {
		return id, "", "", apierr.New("validation_failed").WithDetail("At most 10 MFA factors")
	}
	key, err := NewTOTPKey(s.Cfg.SystemName, email)
	if err != nil {
		return id, "", "", err
	}
	id = uuid.New()
	ct, ver, err := s.Cfg.TOTPKeys.Seal([]byte(key.Secret()), id[:])
	if err != nil {
		return id, "", "", err
	}
	if label == "" {
		label = "Authenticator"
	}
	err = store.New(q).FactorInsertTOTP(ctx, store.FactorInsertTOTPParams{ID: id, UserID: userID, Label: label, SecretEnc: ct, KeyVersion: int32(ver)})
	return id, key.URL(), key.Secret(), err
}

func (s *Service) factorSecret(id uuid.UUID, ct []byte, ver int) (string, error) {
	b, err := s.Cfg.TOTPKeys.Open(ct, ver, id[:])
	return string(b), err
}

// ConfirmTOTPFactor activates an unconfirmed factor after a valid code.
// then runs in the transaction that confirms the factor: its error leaves the factor unconfirmed.
func (s *Service) ConfirmTOTPFactor(ctx context.Context, userID, factorID uuid.UUID, code string, then ...func(pgx.Tx) error) (bool, error) {
	f, err := s.q().FactorPendingSecret(ctx, store.FactorPendingSecretParams{ID: factorID, UserID: userID})
	if err != nil {
		if db.IsNoRows(err) {
			return false, apierr.NotFound()
		}
		return false, err
	}
	sec, err := s.factorSecret(factorID, f.SecretEnc, int(f.KeyVersion))
	if err != nil {
		return false, err
	}
	step, ok := MatchTOTP(sec, code, s.now())
	if !ok {
		return false, nil
	}
	err = s.Tx.WithTx(ctx, func(tx pgx.Tx) error {
		if err := store.New(tx).FactorConfirmTOTP(ctx, store.FactorConfirmTOTPParams{ID: factorID, Step: step}); err != nil {
			return err
		}
		return runAll(tx, then)
	})
	return err == nil, err
}

// PendingTOTPFactor returns the user's unconfirmed TOTP factor id (enrollment session).
func (s *Service) PendingTOTPFactor(ctx context.Context, userID uuid.UUID) (uuid.UUID, error) {
	id, err := s.q().FactorPendingID(ctx, userID)
	if db.IsNoRows(err) {
		return id, apierr.New("invalid_state_transition").WithDetail(":enrollMfa has not been called")
	}
	return id, err
}

// VerifyTOTP matches the code against every confirmed TOTP factor; a step already used (or older) is rejected (replay).
func (s *Service) VerifyTOTP(ctx context.Context, userID uuid.UUID, code string) (bool, error) {
	fs, err := s.q().FactorConfirmedTOTP(ctx, userID)
	if err != nil {
		return false, err
	}
	for _, x := range fs {
		sec, err := s.factorSecret(x.ID, x.SecretEnc, int(x.KeyVersion))
		if err != nil {
			s.Log.Error("totp secret decrypt", "factor", x.ID, "err", err)
			continue
		}
		step, ok := MatchTOTP(sec, code, s.now())
		if !ok {
			continue
		}
		n, err := s.q().FactorAdvanceStep(ctx, store.FactorAdvanceStepParams{ID: x.ID, Step: step})
		if err != nil {
			return false, err
		}
		return n == 1, nil
	}
	return false, nil
}

func normRecovery(c string) string {
	return strings.ToLower(strings.NewReplacer(" ", "", "-", "").Replace(strings.TrimSpace(c)))
}

// recoveryAlphabet has 31 symbols (no i, l, o, 0, 1); recoveryReject = 31*8 is the first byte value rejected so every
// symbol is drawn with the same probability.
const (
	recoveryAlphabet = "abcdefghjkmnpqrstuvwxyz23456789"
	recoveryReject   = 248
	recoveryMACLabel = "webkit-recovery-code-v1"
)

// sampleRecovery returns n uniformly random symbols of recoveryAlphabet, drawing bytes from rnd (rejection sampling).
func sampleRecovery(n int, rnd func(int) []byte) []byte {
	out := make([]byte, 0, n)
	for len(out) < n {
		for _, b := range rnd(n * 2) {
			if b < recoveryReject && len(out) < n {
				out = append(out, recoveryAlphabet[int(b)%len(recoveryAlphabet)])
			}
		}
	}
	return out
}

// recoveryMAC is the stored form of a recovery code: HMAC-SHA256 keyed with a sub-key of the TOTP keyring version
// (HMAC(raw key, label), so the AES key that seals TOTP secrets never MACs directly), over user id || normalised code.
// Binding the user id stops a row from being moved to another account; the key keeps a database dump from being
// brute-forced offline (DECISIONS 2026-12-22, recovery codes).
func recoveryMAC(raw []byte, userID uuid.UUID, code string) []byte {
	sub := hmac.New(sha256.New, raw)
	sub.Write([]byte(recoveryMACLabel))
	m := hmac.New(sha256.New, sub.Sum(nil))
	m.Write(userID[:])
	m.Write([]byte(normRecovery(code)))
	return m.Sum(nil)
}

// recoveryCandidates lists every stored form a code may have: the MAC under each keyring version (the row does not
// record the version, so a rotated keyring still accepts codes made under an older key it still holds) and the
// legacy unkeyed sha256 of codes generated before the MAC (they keep working until used or regenerated).
func (s *Service) recoveryCandidates(userID uuid.UUID, code string) [][]byte {
	out := [][]byte{}
	if k := s.Cfg.TOTPKeys; k != nil {
		for _, v := range k.Versions() {
			out = append(out, recoveryMAC(k.Key(v), userID, code))
		}
	}
	return append(out, sha([]byte(normRecovery(code))))
}

var errNoRecoveryKey = errors.New("auth: recovery codes need the TOTP keyring (WEBKIT_KEYS_TOTP)")

// GenerateRecoveryCodes replaces the user's codes with 10 new single-use codes (shown once).
func (s *Service) GenerateRecoveryCodes(ctx context.Context, q dbq, userID uuid.UUID) ([]string, error) {
	k := s.Cfg.TOTPKeys
	if k == nil {
		return nil, errNoRecoveryKey
	}
	st := store.New(q)
	if err := st.RecoveryDeleteAll(ctx, userID); err != nil {
		return nil, err
	}
	key := k.Key(k.Current())
	codes := make([]string, 10)
	for i := range codes {
		c := sampleRecovery(10, randBytes)
		codes[i] = string(c[:5]) + "-" + string(c[5:])
		if err := st.RecoveryInsert(ctx, store.RecoveryInsertParams{UserID: userID, CodeHash: recoveryMAC(key, userID, codes[i])}); err != nil {
			return nil, err
		}
	}
	return codes, nil
}

// VerifyRecovery consumes one unused code matching any stored form (keyed under any keyring version, or legacy).
// A used code is spent, so there is nothing to upgrade: legacy rows disappear as they are used or regenerated.
func (s *Service) VerifyRecovery(ctx context.Context, userID uuid.UUID, code string) (bool, error) {
	n, err := s.q().RecoveryUseAny(ctx, store.RecoveryUseAnyParams{UserID: userID, CodeHashes: s.recoveryCandidates(userID, code)})
	return n == 1, err
}

// DeleteFactor removes a device; the last confirmed factor cannot be removed (409 in_use).
func (s *Service) DeleteFactor(ctx context.Context, q dbq, userID, factorID uuid.UUID) error {
	st := store.New(q)
	// Lock the owning user row so concurrent deletes cannot both observe otherConfirmed == 1 and drop to zero factors.
	if _, err := st.UserLockStatus(ctx, userID); err != nil {
		if db.IsNoRows(err) {
			return apierr.NotFound()
		}
		return err
	}
	confirmed, err := st.FactorIsConfirmed(ctx, store.FactorIsConfirmedParams{ID: factorID, UserID: userID})
	if err != nil {
		if db.IsNoRows(err) {
			return apierr.NotFound()
		}
		return err
	}
	if confirmed {
		n, err := st.FactorOtherConfirmedCount(ctx, store.FactorOtherConfirmedCountParams{UserID: userID, ID: factorID})
		if err != nil {
			return err
		}
		if n == 0 {
			return apierr.InUse(1)
		}
	}
	return st.FactorDelete(ctx, factorID)
}

// ---- WebAuthn (AUTH-17) ----

type waUser struct {
	id    uuid.UUID
	email string
	name  string
	creds []webauthn.Credential
}

func (u *waUser) WebAuthnID() []byte                         { return u.id[:] }
func (u *waUser) WebAuthnName() string                       { return u.email }
func (u *waUser) WebAuthnDisplayName() string                { return firstNonEmpty(u.name, u.email) }
func (u *waUser) WebAuthnCredentials() []webauthn.Credential { return u.creds }

func firstNonEmpty(a ...string) string {
	for _, x := range a {
		if x != "" {
			return x
		}
	}
	return ""
}

var errWebAuthnOff = apierr.InvalidRequest("Passkeys are not enabled (features.webauthn)")

func (s *Service) loadWAUser(ctx context.Context, userID uuid.UUID) (*waUser, error) {
	u := &waUser{id: userID}
	r, err := s.q().UserEmailName(ctx, userID)
	if err != nil {
		return nil, err
	}
	u.email, u.name = r.Email, r.Name
	creds, err := s.q().WebAuthnCredentials(ctx, userID)
	if err != nil {
		return nil, err
	}
	for _, b := range creds {
		var c webauthn.Credential
		if err := json.Unmarshal(b, &c); err != nil {
			// Damaged stored credential: unusable (fail closed), but logged and counted, never silently (B7-N10).
			besteffort.Do(wklog.WithLogger(ctx, s.Log), besteffort.OpStoredDecode, err, "kind", "webauthn.credential",
				"user_id", userID.String())
			continue
		}
		u.creds = append(u.creds, c)
	}
	return u, nil
}

// BeginWebAuthnRegistration creates an unconfirmed factor and returns the creation options + session data (store it in the session).
func (s *Service) BeginWebAuthnRegistration(ctx context.Context, userID uuid.UUID, label string) (uuid.UUID, *protocol.CredentialCreation, []byte, error) {
	if s.wa == nil {
		return uuid.Nil, nil, nil, errWebAuthnOff
	}
	u, err := s.loadWAUser(ctx, userID)
	if err != nil {
		return uuid.Nil, nil, nil, err
	}
	if n, e := s.factorCount(ctx, s.DB, userID); e != nil {
		return uuid.Nil, nil, nil, e
	} else if n >= MaxFactors {
		return uuid.Nil, nil, nil, apierr.New("validation_failed").WithDetail("At most 10 MFA factors")
	}
	excl := []protocol.CredentialDescriptor{}
	for _, c := range u.creds {
		excl = append(excl, protocol.CredentialDescriptor{Type: protocol.PublicKeyCredentialType, CredentialID: c.ID})
	}
	opts, sd, err := s.wa.BeginRegistration(u, webauthn.WithExclusions(excl))
	if err != nil {
		return uuid.Nil, nil, nil, err
	}
	id := uuid.New()
	if label == "" {
		label = "Passkey"
	}
	if err = s.q().FactorInsertWebAuthn(ctx, store.FactorInsertWebAuthnParams{ID: id, UserID: userID, Label: label}); err != nil {
		return uuid.Nil, nil, nil, err
	}
	b, err := json.Marshal(sd)
	if err != nil {
		return uuid.Nil, nil, nil, err
	}
	return id, opts, b, nil
}

// then runs in the transaction that stores the credential, as in ConfirmTOTPFactor.
func (s *Service) FinishWebAuthnRegistration(ctx context.Context, userID, factorID uuid.UUID, sessionData, attestation []byte, then ...func(pgx.Tx) error) error {
	if s.wa == nil {
		return errWebAuthnOff
	}
	var sd webauthn.SessionData
	if err := json.Unmarshal(sessionData, &sd); err != nil {
		return apierr.InvalidRequest("No passkey registration in progress")
	}
	u, err := s.loadWAUser(ctx, userID)
	if err != nil {
		return err
	}
	parsed, err := protocol.ParseCredentialCreationResponseBody(bytes.NewReader(attestation))
	if err != nil {
		return apierr.InvalidRequest("Invalid attestation")
	}
	cred, err := s.wa.CreateCredential(u, sd, parsed)
	if err != nil {
		return apierr.InvalidRequest("Invalid attestation")
	}
	cj, err := json.Marshal(cred)
	if err != nil {
		return err
	}
	return s.Tx.WithTx(ctx, func(tx pgx.Tx) error {
		q := store.New(tx)
		// First, so a factor that is gone or belongs to someone else never gets a credential.
		n, err := q.FactorConfirmWebAuthn(ctx, store.FactorConfirmWebAuthnParams{ID: factorID, UserID: userID})
		if err != nil {
			return err
		}
		if n == 0 {
			return apierr.New("not_found")
		}
		if err := q.WebAuthnCredentialInsert(ctx, store.WebAuthnCredentialInsertParams{FactorID: factorID, CredentialID: cred.ID, Credential: cj}); err != nil {
			return err
		}
		return runAll(tx, then)
	})
}

func runAll(tx pgx.Tx, fns []func(pgx.Tx) error) error {
	for _, fn := range fns {
		if err := fn(tx); err != nil {
			return err
		}
	}
	return nil
}

// BeginWebAuthnLogin returns request options + session data for the MFA step.
func (s *Service) BeginWebAuthnLogin(ctx context.Context, userID uuid.UUID) (*protocol.CredentialAssertion, []byte, error) {
	if s.wa == nil {
		return nil, nil, errWebAuthnOff
	}
	u, err := s.loadWAUser(ctx, userID)
	if err != nil {
		return nil, nil, err
	}
	if len(u.creds) == 0 {
		return nil, nil, apierr.New("invalid_credentials")
	}
	opts, sd, err := s.wa.BeginLogin(u)
	if err != nil {
		return nil, nil, err
	}
	b, err := json.Marshal(sd)
	if err != nil {
		return nil, nil, err
	}
	return opts, b, nil
}

func (s *Service) VerifyWebAuthn(ctx context.Context, userID uuid.UUID, sessionData, assertion []byte) (bool, error) {
	if s.wa == nil {
		return false, errWebAuthnOff
	}
	var sd webauthn.SessionData
	if json.Unmarshal(sessionData, &sd) != nil {
		return false, nil
	}
	u, err := s.loadWAUser(ctx, userID)
	if err != nil {
		return false, err
	}
	parsed, err := protocol.ParseCredentialRequestResponseBody(bytes.NewReader(assertion))
	if err != nil {
		return false, nil
	}
	cred, err := s.wa.ValidateLogin(u, sd, parsed)
	if err != nil {
		return false, nil
	}
	if cred.Authenticator.CloneWarning {
		// The signature counter went backwards: two copies of the key are in use. Synced passkeys always report 0 and
		// never get here. Refuse (the user still has the other factors); the stored counter stays as it was.
		s.Log.Warn("passkey refused: signature counter went backwards, the authenticator may be cloned", "user_id", userID)
		return false, nil
	}
	cj, err := json.Marshal(cred)
	if err != nil {
		return false, err
	}
	err = s.q().WebAuthnCredentialUpdate(ctx, store.WebAuthnCredentialUpdateParams{CredentialID: cred.ID, Credential: cj})
	return err == nil, err
}
