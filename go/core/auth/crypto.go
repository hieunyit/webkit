package auth

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// Keyring holds versioned 32-byte keys parsed from an env var "1:<base64>,2:<base64>". The highest version encrypts.
type Keyring struct {
	keys map[int][]byte
	cur  int
}

func ParseKeyring(s string) (*Keyring, error) {
	k := &Keyring{keys: map[int][]byte{}}
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		v, b64, ok := strings.Cut(part, ":")
		if !ok {
			return nil, errors.New("keyring entry must be <version>:<base64>")
		}
		ver, err := strconv.Atoi(v)
		if err != nil || ver <= 0 {
			return nil, errors.New("bad key version")
		}
		raw, err := base64.StdEncoding.DecodeString(b64)
		if err != nil || len(raw) != 32 {
			return nil, errors.New("key must be 32 bytes base64")
		}
		k.keys[ver] = raw
		if ver > k.cur {
			k.cur = ver
		}
	}
	if len(k.keys) == 0 {
		return nil, errors.New("empty keyring")
	}
	return k, nil
}

func (k *Keyring) Versions() []int {
	var v []int
	for ver := range k.keys {
		v = append(v, ver)
	}
	sort.Ints(v)
	return v
}

func (k *Keyring) gcm(ver int) (cipher.AEAD, error) {
	key, ok := k.keys[ver]
	if !ok {
		return nil, fmt.Errorf("unknown key version %d", ver)
	}
	b, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(b)
}

// Seal encrypts plaintext with the current key (AES-256-GCM); aad binds the ciphertext to its owner.
func (k *Keyring) Seal(plain, aad []byte) (ct []byte, ver int, err error) {
	g, err := k.gcm(k.cur)
	if err != nil {
		return nil, 0, err
	}
	nonce := make([]byte, g.NonceSize())
	if _, err = rand.Read(nonce); err != nil {
		return nil, 0, err
	}
	return g.Seal(nonce, nonce, plain, aad), k.cur, nil
}

func (k *Keyring) Open(ct []byte, ver int, aad []byte) ([]byte, error) {
	g, err := k.gcm(ver)
	if err != nil {
		return nil, err
	}
	if len(ct) < g.NonceSize() {
		return nil, errors.New("ciphertext too short")
	}
	return g.Open(nil, ct[:g.NonceSize()], ct[g.NonceSize():], aad)
}

func (k *Keyring) Current() int { return k.cur }

// Key returns the raw key of a version (used to derive HMAC keys); nil if unknown.
func (k *Keyring) Key(ver int) []byte { return k.keys[ver] }

func sha(b []byte) []byte { h := sha256.Sum256(b); return h[:] }

func randBytes(n int) []byte {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return b
}

func randToken(n int) string { return base64.RawURLEncoding.EncodeToString(randBytes(n)) }

const alnum = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"

// randAlnum returns n uniformly random [A-Za-z0-9] characters (rejection sampling).
func randAlnum(n int) string {
	out := make([]byte, 0, n)
	for len(out) < n {
		for _, b := range randBytes(n * 2) {
			if b < 248 && len(out) < n { // 248 = 62*4
				out = append(out, alnum[int(b)%62])
			}
		}
	}
	return string(out)
}
