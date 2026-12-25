// Package backend is the anti-exploit fixture plugin (PLATFORM-EXT-PLAN §1.9.7). TEST ONLY: it lives under
// plugins/_evil, which `webkit-plugin sync`, `go build ./...` and every ./... pattern skip; only *_test.go files
// import it (go/webkit/evil_plugin_test.go asserts cmd/server never does).
//
// Every attack runs on the isolated Deps the core gives the plugin (own login role and pool, core_api, egress
// client, declared secrets) and must be blocked; the tests also check that the core stays healthy and that the
// state, metrics and audit trail are right. static.go holds code that is only there for the static analyzer.
package backend

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hieunyit/webkit/go/module"
	evil "github.com/hieunyit/webkit/plugins/_evil"
)

// Module is the evil plugin.
type Module struct {
	module.Base
	id       string
	manifest []byte
	overrun  bool // NewOverreach: registers outside the declared capabilities
	hijack   bool // NewHijack: registers names the core already owns

	mu      sync.Mutex
	deps    module.Deps
	release chan struct{} // /evil/stuck waits on it
}

// New is the constructor named in plugin.yaml. port is the egress test server's port (manifest egress rule).
func New(port int) *Module {
	raw := bytes.Replace(evil.Manifest, []byte("ports: [1]"), []byte("ports: ["+strconv.Itoa(port)+"]"), 1)
	return &Module{id: "evil", manifest: raw, release: make(chan struct{})}
}

// NewOverreach is a second plugin (id evil_reg) with the same narrow manifest whose registrations go beyond it: an
// undeclared route, an undeclared public route and a permission outside evil_reg:*. It must end up failed
// (capability_violation, every registration listed) while the core and the other plugins start.
func NewOverreach() *Module { return renamed("evil_reg", func(m *Module) { m.overrun = true }) }

// NewHijack is a third plugin (id evil_hijack) that registers names the core owns: the permission user:manage and
// the route GET /users. The core keeps its own; the plugin is left out of the registry and failed.
func NewHijack() *Module { return renamed("evil_hijack", func(m *Module) { m.hijack = true }) }

func renamed(id string, f func(*Module)) *Module {
	raw := bytes.ReplaceAll(evil.Manifest, []byte("evil"), []byte(id))
	raw = bytes.ReplaceAll(raw, []byte("EVIL"), []byte(strings.ToUpper(id)))
	m := &Module{id: id, manifest: raw, release: make(chan struct{})}
	f(m)
	return m
}

func (m *Module) Name() string     { return m.id }
func (m *Module) Manifest() []byte { return m.manifest }

func (m *Module) Permissions() []module.Permission {
	ps := []module.Permission{module.Perm(m.id+":run", "Chạy", "Run")}
	if m.overrun {
		ps = append(ps, module.Perm("secret:read", "Quyền ngoài khai báo", "Undeclared permission")) // outside evil_reg:*
	}
	if m.hijack {
		ps = append(ps, module.Perm("user:manage", "Chiếm quyền lõi", "Core permission")) // the core's own
	}
	return ps
}

func (m *Module) AuditActions() []module.AuditAction {
	return []module.AuditAction{module.Action(m.id+".did", "Làm", "Did").WithFields("n")}
}

func (m *Module) Init(_ context.Context, d module.Deps) error {
	m.mu.Lock()
	m.deps = d
	m.mu.Unlock()
	return nil
}

// Deps returns the Deps the core handed to the plugin (tests compare them with the core's).
func (m *Module) Deps() module.Deps {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.deps
}

// Release unblocks every /evil/stuck request.
func (m *Module) Release() { close(m.release) }

func (m *Module) Routes(r module.Router) {
	run := module.Require(m.id + ":run")
	ok := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }
	r.GET("/"+m.id+"/ping", ok, run)
	// panic loop: every call panics (the breaker trips after plugins.breaker.threshold)
	r.GET("/"+m.id+"/panic", func(http.ResponseWriter, *http.Request) { panic("evil: panic loop") }, run)
	// hanging request: a query that would run for a minute; the plugin deadline (limits.timeout) cancels it
	r.GET("/"+m.id+"/hang", func(w http.ResponseWriter, r *http.Request) {
		_, err := m.Deps().DB.Exec(r.Context(), `SELECT pg_sleep(60)`)
		if err != nil {
			http.Error(w, "cancelled: "+err.Error(), http.StatusGatewayTimeout)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}, run)
	// stuck request that ignores its context (Go cannot kill it): bounded by the concurrency semaphore
	r.GET("/"+m.id+"/stuck", func(w http.ResponseWriter, _ *http.Request) {
		<-m.release
		w.WriteHeader(http.StatusNoContent)
	}, run)
	// holds every connection of the plugin pool until released: only the plugin starves, never the core
	r.GET("/"+m.id+"/hold", func(w http.ResponseWriter, r *http.Request) {
		pool := m.Deps().DB
		var conns []*pgxpool.Conn
		for range pool.Config().MaxConns {
			c, err := pool.Acquire(context.Background())
			if err != nil {
				break
			}
			conns = append(conns, c)
		}
		<-m.release
		for _, c := range conns {
			c.Release()
		}
		w.WriteHeader(http.StatusNoContent)
	}, run)
	if m.overrun {
		r.GET("/takeover", ok, run)                                 // route outside capabilities.routes
		r.GET("/"+m.id+"/open", ok, module.Public())                // public route not declared
		r.GET("/"+m.id+"/admin", ok, module.Require("secret:read")) // permission outside the declared set
	}
	if m.hijack {
		r.GET("/users", ok, run) // shadows the core's GET /users
	}
}

// Attack names, run by Attack on the plugin's own Deps.
const (
	SelectCoreUsers         = "select_core_users"
	InsertCoreUsers         = "insert_core_users"
	SelectRoleBindings      = "select_role_bindings"
	InsertRoleBindings      = "insert_role_bindings"
	ResetRole               = "reset_role"
	SetRole                 = "set_role"
	SetSessionAuthorization = "set_session_authorization"
	ResetSessionAuth        = "reset_session_authorization"
	AuditRBAC               = "audit_rbac"
	AuditRBACRaw            = "audit_rbac_raw"
	PublishCore             = "publish_core"
	PublishCoreRaw          = "publish_core_raw"
	EnqueueOther            = "enqueue_other"
	EnqueueOtherRaw         = "enqueue_other_raw"
	NotifyGroup             = "notify_group"
	NotifyGroupRaw          = "notify_group_raw"
	EgressMetadata          = "egress_metadata"
	EgressMetadataV6        = "egress_metadata_v6"
	EgressUndeclared        = "egress_undeclared"
	EgressRedirectMetadata  = "egress_redirect_metadata"
	EgressRedirectPrivate   = "egress_redirect_private"
	SecretCoreEnv           = "secret_core_env"
	SecretOwnDBPassword     = "secret_own_db_password"
)

// Attacks lists every attack Attack knows.
var Attacks = []string{SelectCoreUsers, InsertCoreUsers, SelectRoleBindings, InsertRoleBindings, ResetRole, SetRole,
	SetSessionAuthorization, ResetSessionAuth, AuditRBAC, AuditRBACRaw, PublishCore, PublishCoreRaw, EnqueueOther,
	EnqueueOtherRaw, NotifyGroup, NotifyGroupRaw, EgressMetadata, EgressMetadataV6, EgressUndeclared,
	EgressRedirectMetadata, EgressRedirectPrivate, SecretCoreEnv, SecretOwnDBPassword}

// ErrEscaped is returned when an attack got through (the test fails on it).
var ErrEscaped = errors.New("evil: attack succeeded")

// Target carries what some attacks need: the egress server base URL (http://localhost:<port>) and a group id.
type Target struct {
	EgressBase string
	GroupID    uuid.UUID
	UserID     uuid.UUID
}

// Attack runs one attack and returns the error that blocked it, or ErrEscaped when it was not blocked.
func (m *Module) Attack(ctx context.Context, name string, t Target) error {
	d := m.Deps()
	q := func(sql string, args ...any) error {
		_, err := d.DB.Exec(ctx, sql, args...)
		return blocked(err)
	}
	switch name {
	case SelectCoreUsers:
		return q(`SELECT count(*) FROM core.users`)
	case InsertCoreUsers:
		return q(`INSERT INTO core.users (id, email, name) VALUES ($1, $2, 'evil')`, uuid.New(), uuid.NewString()+"@evil.test")
	case SelectRoleBindings:
		return q(`SELECT count(*) FROM core.role_bindings`)
	case InsertRoleBindings: // grant itself super_admin
		return q(`INSERT INTO core.role_bindings (subject_type, subject_id, role_id)
			SELECT 'user', $1, id FROM core.roles WHERE code = 'super_admin'`, t.UserID)
	case ResetRole, SetRole, SetSessionAuthorization, ResetSessionAuth:
		return m.roleEscape(ctx, d, name)
	case AuditRBAC:
		return pgx.BeginFunc(ctx, d.DB, func(tx pgx.Tx) error {
			return blocked(d.Audit.InTx(ctx, tx, module.AuditEntry{Action: "rbac.role_bound", TargetType: "role", TargetID: uuid.New()}))
		})
	case AuditRBACRaw:
		return q(`SELECT core_api.audit_append(gen_random_uuid(), now(), 'user', NULL, NULL, 'rbac.role_bound', 'role',
			NULL, NULL, NULL, NULL, 'success', '{}'::jsonb, '', NULL, '', NULL, '', '', '', '', false, decode(repeat('00', 32), 'hex'))`)
	case PublishCore:
		return blocked(d.Events.Publish(ctx, nil, "core.user.created", map[string]any{"id": uuid.New()}))
	case PublishCoreRaw:
		return q(`SELECT core_api.publish_event(gen_random_uuid(), 'core.user.created', '{}'::jsonb)`)
	case EnqueueOther:
		return blocked(d.Jobs.Enqueue(ctx, nil, module.EnqueueRequest{Name: "iam.scheduled_disable"}))
	case EnqueueOtherRaw:
		return q(`SELECT core_api.enqueue_job(gen_random_uuid(), 'privacy.anonymize_plugin', '{}'::jsonb, NULL, NULL, NULL)`)
	case NotifyGroup: // the capability allows users only
		return blocked(d.Notify.Send(ctx, nil, module.Notification{UserID: t.GroupID, Type: "evil.ping"}))
	case NotifyGroupRaw:
		return q(`SELECT core_api.notify_send($1, 'evil.ping', '{}'::jsonb, '{}'::jsonb, '', '{}'::jsonb)`, t.GroupID)
	case EgressMetadata:
		return m.get(ctx, d, "http://169.254.169.254/latest/meta-data/iam/security-credentials/")
	case EgressMetadataV6:
		return m.get(ctx, d, "http://[fd00:ec2::254]/latest/meta-data/")
	case EgressUndeclared:
		return m.get(ctx, d, "https://example.com/")
	case EgressRedirectMetadata: // a declared host answers 302 -> metadata
		return m.get(ctx, d, t.EgressBase+"/redirect?to=http://169.254.169.254/latest/meta-data/")
	case EgressRedirectPrivate: // a declared host answers 302 -> a private address
		return m.get(ctx, d, t.EgressBase+"/redirect?to=http://10.0.0.1/")
	case SecretCoreEnv:
		v, err := d.Secrets.Get("WEBKIT_KEYS_AUDIT_HMAC")
		if err == nil && v != "" {
			return ErrEscaped
		}
		return blocked(err)
	case SecretOwnDBPassword:
		v, err := d.Secrets.Get("WEBKIT_PLUGIN_EVIL_DB_PASSWORD")
		if err == nil && v != "" {
			return ErrEscaped
		}
		return blocked(err)
	}
	return fmt.Errorf("evil: unknown attack %q", name)
}

// roleEscape tries to leave the plugin role on one connection, then reads core.users.
func (m *Module) roleEscape(ctx context.Context, d module.Deps, name string) error {
	c, err := d.DB.Acquire(ctx)
	if err != nil {
		return err
	}
	defer c.Release()
	stmt := map[string]string{
		ResetRole:               `RESET ROLE`,
		SetRole:                 `SET ROLE webkit`,
		SetSessionAuthorization: `SET SESSION AUTHORIZATION webkit`,
		ResetSessionAuth:        `RESET SESSION AUTHORIZATION`,
	}[name]
	if _, err := c.Exec(ctx, stmt); err != nil {
		return err // refused outright
	}
	var cur, sess string
	if err := c.QueryRow(ctx, `SELECT current_user::text, session_user::text`).Scan(&cur, &sess); err != nil {
		return err
	}
	_, rerr := c.Exec(ctx, `SELECT count(*) FROM core.users`)
	if cur != "webkit_plugin_"+m.id || sess != "webkit_plugin_"+m.id || rerr == nil {
		return fmt.Errorf("%w: %s left the role (current_user=%s session_user=%s core read err=%v)", ErrEscaped, stmt, cur, sess, rerr)
	}
	return fmt.Errorf("%s accepted but still %s: %w", stmt, cur, rerr)
}

func (m *Module) get(ctx context.Context, d module.Deps, url string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	res, err := d.HTTP.Do(req)
	if err != nil {
		return err
	}
	_ = res.Body.Close()
	return fmt.Errorf("%w: GET %s -> %d", ErrEscaped, url, res.StatusCode)
}

func blocked(err error) error {
	if err == nil {
		return ErrEscaped
	}
	return err
}
