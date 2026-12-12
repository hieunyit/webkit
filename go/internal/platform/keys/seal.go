package keys

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strconv"
	"strings"
)

// Seal encrypts plaintext with AES-256-GCM under a key derived from the keyring's current version and the purpose
// label (so a key shared across features never encrypts two kinds of data with the same raw key).
// Output: "<version>.<base64url(nonce||ciphertext)>". Used to keep one-time secrets out of the database in clear (SEC-11).
func (k *Keyring) Seal(purpose string, plaintext []byte) (string, error) {
	ver := k.cur
	gcm, err := k.gcm(ver, purpose)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	out := gcm.Seal(nonce, nonce, plaintext, []byte(purpose))
	return strconv.Itoa(ver) + "." + base64.RawURLEncoding.EncodeToString(out), nil
}

// Open reverses Seal, using whichever key version produced the ciphertext (rotation-safe).
func (k *Keyring) Open(purpose, sealed string) ([]byte, error) {
	vs, b64, ok := strings.Cut(sealed, ".")
	if !ok {
		return nil, errors.New("keys: malformed sealed value")
	}
	ver, err := strconv.Atoi(vs)
	if err != nil {
		return nil, errors.New("keys: malformed sealed value")
	}
	raw, err := base64.RawURLEncoding.DecodeString(b64)
	if err != nil {
		return nil, errors.New("keys: malformed sealed value")
	}
	gcm, err := k.gcm(ver, purpose)
	if err != nil {
		return nil, err
	}
	if len(raw) < gcm.NonceSize() {
		return nil, errors.New("keys: malformed sealed value")
	}
	return gcm.Open(nil, raw[:gcm.NonceSize()], raw[gcm.NonceSize():], []byte(purpose))
}

func (k *Keyring) gcm(ver int, purpose string) (cipher.AEAD, error) {
	raw := k.keys[ver]
	if raw == nil {
		return nil, errors.New("keys: unknown key version")
	}
	m := hmac.New(sha256.New, raw)
	m.Write([]byte("webkit-seal-v1:" + purpose))
	blk, err := aes.NewCipher(m.Sum(nil))
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(blk)
}

// Derive returns a keyring whose every version is HKDF-SHA256(raw key, info="webkit-derive-v1:"+label), 32 bytes.
// It lets a feature that has no key of its own of its own run on a labelled sub-key of a root keyring, so the root
// key never encrypts that feature's data directly and rotating the root rotates the sub-key (same versions).
func (k *Keyring) Derive(label string) (*Keyring, error) {
	out := make(map[int][]byte, len(k.keys))
	for ver, raw := range k.keys {
		d, err := hkdf.Key(sha256.New, raw, nil, "webkit-derive-v1:"+label, 32)
		if err != nil {
			return nil, err
		}
		out[ver] = d
	}
	return NewFromMap(out)
}
