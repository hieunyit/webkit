package auth

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/internal/platform/metrics"
	"github.com/hieunyit/webkit/go/internal/platform/rediskit"
)

// PrincipalTTL bounds how long a cached session or permission answer may outlive a change whose invalidation was lost
// (Redis down at that moment), and the expiry time of a binding or membership. Accepted by the maintainer on 2026-12-14.
const PrincipalTTL = 5 * time.Second

const (
	epochTTL       = time.Minute // longer than any entry or fill it has to outlive
	maxCachedPerms = 64
	maxCachedIDs   = 200
)

// PrincipalCache keeps, in Redis, what every authenticated read asks PostgreSQL for again: the session with its owner,
// and the owner's permission answers (docs/adr/ADR-redis-optional.md, step 3). PostgreSQL stays the source of truth:
//   - only GET and HEAD outside /auth/ read the cache, every other request reads PostgreSQL;
//   - Invalidator drops entries when a write to one of the tables behind them commits, whichever code did it;
//   - any Redis error or doubt is a miss.
//
// Entries are sealed with a key derived from the CSRF key and bound to their Redis key: write access to Redis is not a
// way to forge a session or a permission, and no name or e-mail is readable there.
//
// Keys: ps:<id_hash> entry; pu:<user> set of the user's entry keys; pe epoch of all entries, replaced to drop them all;
// pi replaced by every invalidation, so that a fill which read PostgreSQL before it is refused.
type PrincipalCache struct {
	r    *rediskit.Client
	aead cipher.AEAD // nil = this process only invalidates (CLI, migrate job)
	now  func() time.Time
}

// NewPrincipalCache: without UseKey the cache only invalidates.
func NewPrincipalCache(r *rediskit.Client) *PrincipalCache {
	return &PrincipalCache{r: r, now: time.Now}
}

// UseKey enables reads. Every pod must derive the same key; entries sealed with another one are misses.
func (c *PrincipalCache) UseKey(csrfKey []byte) error {
	m := hmac.New(sha256.New, csrfKey)
	m.Write([]byte("webkit principal cache v1"))
	b, err := aes.NewCipher(m.Sum(nil))
	if err != nil {
		return err
	}
	c.aead, err = cipher.NewGCM(b)
	return err
}

type principalData struct {
	At                  time.Time // when PostgreSQL was read; TTL is checked against it too
	Epoch               string
	Sess                Session
	Name, Email, Status string
	Super               bool
	Perms               map[string]bool        `json:",omitempty"`
	IDs                 map[string][]uuid.UUID `json:",omitempty"`
}

// principal is the cached entry of one request. Parallel goroutines of the request may share it.
type principal struct {
	c     *PrincipalCache
	key   string
	mu    sync.Mutex
	raw   string // the sealed value this request read or wrote; "" = not stored, learn nothing
	d     principalData
	dirty bool
}

var (
	// KEYS entry, pi, pu:<user>  ARGV pi seen before PostgreSQL was read, value, ttl ms
	fillScript = rediskit.NewScript(`if (redis.call('GET',KEYS[2]) or '')~=ARGV[1] then return 0 end
redis.call('SET',KEYS[1],ARGV[2],'PX',ARGV[3])
redis.call('SADD',KEYS[3],KEYS[1])
redis.call('PEXPIRE',KEYS[3],ARGV[3])
return 1`)
	// KEYS entry  ARGV old value, new value: an entry dropped or replaced meanwhile stays that way; the TTL is kept
	learnScript = rediskit.NewScript(`if redis.call('GET',KEYS[1])~=ARGV[1] then return 0 end
redis.call('SET',KEYS[1],ARGV[2],'KEEPTTL')
return 1`)
	// KEYS pi, pe  ARGV token, epoch ttl ms, all(0/1), number of sessions, session keys..., user set keys...
	dropScript = rediskit.NewScript(`redis.call('SET',KEYS[1],ARGV[1],'PX',ARGV[2])
if ARGV[3]=='1' then redis.call('SET',KEYS[2],ARGV[1],'PX',ARGV[2]) return 1 end
local n=tonumber(ARGV[4])
for i=5,#ARGV do
  if i<5+n then redis.call('DEL',ARGV[i])
  else
    for _,k in ipairs(redis.call('SMEMBERS',ARGV[i])) do redis.call('DEL',k) end
    redis.call('DEL',ARGV[i])
  end
end
return 1`)
)

func (c *PrincipalCache) sessionKey(h []byte) string  { return c.r.Plain("ps", hex.EncodeToString(h)) }
func (c *PrincipalCache) userKey(id uuid.UUID) string { return c.r.Plain("pu", id.String()) }

func (c *PrincipalCache) seal(key string, d *principalData) (string, error) {
	raw, err := json.Marshal(d)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, c.aead.NonceSize(), c.aead.NonceSize()+len(raw)+c.aead.Overhead())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	return string(c.aead.Seal(nonce, nonce, raw, []byte(key))), nil
}

func (c *PrincipalCache) open(key, v string, d *principalData) bool {
	n := c.aead.NonceSize()
	if len(v) < n {
		return false
	}
	raw, err := c.aead.Open(nil, []byte(v[:n]), []byte(v[n:]), []byte(key))
	return err == nil && json.Unmarshal(raw, d) == nil
}

// get returns the cached entry, or on a miss the fill token for put ("", false = do not fill).
func (c *PrincipalCache) get(ctx context.Context, h []byte) (p *principal, fill principalFill) {
	key := c.sessionKey(h)
	v, err := c.r.MGet(ctx, key, c.r.Plain("pe"), c.r.Plain("pi"))
	if err != nil {
		metrics.PrincipalCache.WithLabelValues("error").Inc()
		return nil, principalFill{}
	}
	now := c.now()
	fill = principalFill{ok: true, at: now, epoch: v[1], inval: v[2]}
	p = &principal{c: c, key: key, raw: v[0]}
	if v[0] == "" || !c.open(key, v[0], &p.d) || p.d.Epoch != v[1] || now.Sub(p.d.At) > PrincipalTTL || p.d.At.Sub(now) > PrincipalTTL {
		metrics.PrincipalCache.WithLabelValues("miss").Inc()
		return nil, fill
	}
	return p, fill
}

type principalFill struct {
	ok           bool
	at           time.Time
	epoch, inval string
}

// put stores sess, read from PostgreSQL after get returned f. It is refused when anything was invalidated in between.
func (c *PrincipalCache) put(ctx context.Context, sess *Session, f principalFill) *principal {
	if !f.ok {
		return nil
	}
	p := &principal{c: c, key: c.sessionKey(sess.IDHash), d: principalData{At: f.at, Epoch: f.epoch, Sess: *sess,
		Name: sess.userName, Email: sess.userEmail, Status: sess.userStatus, Super: sess.userSuper}}
	raw, err := c.seal(p.key, &p.d)
	if err != nil {
		return nil
	}
	n, err := c.r.Run(ctx, "fill", false, fillScript, []string{p.key, c.r.Plain("pi"), c.userKey(sess.UserID)}, f.inval, raw, PrincipalTTL.Milliseconds())
	if err != nil || n != 1 {
		return nil
	}
	p.raw = raw
	return p
}

// session is the cached session as a fresh value: handlers may change it.
func (p *principal) session() *Session {
	s := p.d.Sess
	s.userName, s.userEmail, s.userStatus, s.userSuper, s.principal = p.d.Name, p.d.Email, p.d.Status, p.d.Super, p
	return &s
}

// flush stores the permission answers this request learned, in one write.
func (p *principal) flush(ctx context.Context) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.dirty || p.raw == "" {
		return
	}
	p.dirty = false
	raw, err := p.c.seal(p.key, &p.d)
	if err != nil {
		return
	}
	if n, err := p.c.r.Run(ctx, "learn", false, learnScript, []string{p.key}, p.raw, raw); err == nil && n == 1 {
		p.raw = raw
		return
	}
	p.raw = ""
}

func principalFor(ctx context.Context, user uuid.UUID) *principal {
	s, ok := SessionFrom(ctx)
	if !ok || s == nil || s.principal == nil || s.UserID != user {
		return nil
	}
	if p := s.principal; p.c.now().Sub(p.d.At) <= PrincipalTTL { // a long download or stream outlives its entry
		return p
	}
	return nil
}

// CachedPerm answers a yes/no permission question about user from the request's cached session, or asks load. key must
// hold everything the answer depends on besides the user and the tables Invalidator watches.
func CachedPerm(ctx context.Context, user uuid.UUID, key string, load func() (bool, error)) (bool, error) {
	p := principalFor(ctx, user)
	if p == nil {
		return load()
	}
	p.mu.Lock()
	v, hit := p.d.Perms[key]
	p.mu.Unlock()
	if hit {
		return v, nil
	}
	v, err := load()
	if err == nil {
		p.mu.Lock()
		if len(p.d.Perms) < maxCachedPerms {
			if p.d.Perms == nil {
				p.d.Perms = map[string]bool{}
			}
			p.d.Perms[key], p.dirty = v, true
		}
		p.mu.Unlock()
	}
	return v, err
}

// CachedScopeIDs is CachedPerm for the list of scopes the user holds a permission on. The slice is the caller's.
func CachedScopeIDs(ctx context.Context, user uuid.UUID, key string, load func() ([]uuid.UUID, error)) ([]uuid.UUID, error) {
	p := principalFor(ctx, user)
	if p == nil {
		return load()
	}
	p.mu.Lock()
	v, hit := p.d.IDs[key]
	p.mu.Unlock()
	if hit {
		return append([]uuid.UUID(nil), v...), nil
	}
	v, err := load()
	if err == nil && len(v) <= maxCachedIDs {
		p.mu.Lock()
		if len(p.d.IDs) < maxCachedPerms {
			if p.d.IDs == nil {
				p.d.IDs = map[string][]uuid.UUID{}
			}
			p.d.IDs[key], p.dirty = append([]uuid.UUID{}, v...), true
		}
		p.mu.Unlock()
	}
	return v, err
}

// drop removes entries, or all of them, and stops fills that are under way.
func (c *PrincipalCache) drop(ctx context.Context, all bool, sessions [][]byte, users []uuid.UUID) error {
	flag := "0"
	if all {
		flag, sessions, users = "1", nil, nil
	}
	args := []any{uuid.NewString(), epochTTL.Milliseconds(), flag, len(sessions)}
	for _, h := range sessions {
		args = append(args, c.sessionKey(h))
	}
	for _, u := range users {
		args = append(args, c.userKey(u))
	}
	// The change is committed: the end of the request that made it must not stop the invalidation.
	_, err := c.r.Run(context.WithoutCancel(ctx), "invalidate", true, dropScript, []string{c.r.Plain("pi"), c.r.Plain("pe")}, args...)
	if err != nil {
		metrics.PrincipalCache.WithLabelValues("invalidation_lost").Inc()
	}
	return err
}
