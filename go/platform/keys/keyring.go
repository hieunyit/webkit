// Package keys provides versioned symmetric keyrings for key rotation (OPS-06).
// Format matches WEBKIT_KEYS_* env vars: "1:<base64>,2:<base64>" (highest version signs/encrypts; older versions verify/decrypt).
package keys

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

type Keyring struct {
	keys map[int][]byte
	cur  int
}

// Parse parses "1:<base64>,2:<base64>" (also accepts optional "v" prefix like "v1:<base64>").
func Parse(s string) (*Keyring, error) {
	k := &Keyring{keys: map[int][]byte{}}
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		vStr, b64, ok := strings.Cut(part, ":")
		if !ok {
			return nil, errors.New("keyring entry must be <version>:<base64>")
		}
		vStr = strings.TrimPrefix(strings.TrimSpace(vStr), "v")
		ver, err := strconv.Atoi(vStr)
		if err != nil || ver <= 0 {
			return nil, fmt.Errorf("invalid key version %q", vStr)
		}
		raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(b64))
		if err != nil {
			raw, err = base64.RawURLEncoding.DecodeString(strings.TrimSpace(b64))
		}
		if err != nil || len(raw) < 16 {
			return nil, fmt.Errorf("key version %d must be valid base64 (>= 16 bytes)", ver)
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

// NewFromMap builds a keyring directly from version->key bytes (useful in tests).
func NewFromMap(m map[int][]byte) (*Keyring, error) {
	k := &Keyring{keys: make(map[int][]byte, len(m))}
	for ver, raw := range m {
		if ver <= 0 || len(raw) < 16 {
			return nil, fmt.Errorf("invalid key entry %d", ver)
		}
		cp := make([]byte, len(raw))
		copy(cp, raw)
		k.keys[ver] = cp
		if ver > k.cur {
			k.cur = ver
		}
	}
	if len(k.keys) == 0 {
		return nil, errors.New("empty keyring")
	}
	return k, nil
}

// Generate creates a fresh 32-byte key at version 1.
func Generate() (*Keyring, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return nil, err
	}
	return NewFromMap(map[int][]byte{1: raw})
}

func (k *Keyring) Current() int { return k.cur }

func (k *Keyring) Key(ver int) []byte { return k.keys[ver] }

func (k *Keyring) Versions() []int {
	out := make([]int, 0, len(k.keys))
	for ver := range k.keys {
		out = append(out, ver)
	}
	sort.Ints(out)
	return out
}

// Sign computes HMAC-SHA256 using the current key version.
func (k *Keyring) Sign(data []byte) (ver int, sig []byte, err error) {
	key, ok := k.keys[k.cur]
	if !ok {
		return 0, nil, errors.New("keyring has no current key")
	}
	mac := hmac.New(sha256.New, key)
	mac.Write(data)
	return k.cur, mac.Sum(nil), nil
}

// Verify verifies an HMAC-SHA256 signature against the specified key version.
func (k *Keyring) Verify(ver int, data, sig []byte) bool {
	key, ok := k.keys[ver]
	if !ok {
		return false
	}
	mac := hmac.New(sha256.New, key)
	mac.Write(data)
	return hmac.Equal(mac.Sum(nil), sig)
}

// Format serializes the keyring back to "<ver>:<base64>,..." for key rotation tools (OPS-06).
func (k *Keyring) Format() string {
	vers := k.Versions()
	parts := make([]string, 0, len(vers))
	for _, v := range vers {
		parts = append(parts, fmt.Sprintf("%d:%s", v, base64.StdEncoding.EncodeToString(k.keys[v])))
	}
	return strings.Join(parts, ",")
}
