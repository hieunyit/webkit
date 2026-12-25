package pluginiso

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/platform/db"
)

// ErrNoPassword: no WEBKIT_PLUGIN_<ID>_DB_PASSWORD / _DB_URL outside a dev deploy environment.
var ErrNoPassword = errors.New("pluginiso: plugin DB password not set")

// Password returns the DB password of plugin id: env PasswordEnv(id); else, in dev deploy environments only, a
// password derived from the plugin id alone, so `docker compose up` works without a Secret per plugin and migrate
// (WEBKIT_DB_MIGRATE_URL) and serve (WEBKIT_DB_URL) agree. Such a password is not secret: it is for local databases.
func Password(id, deployEnv string, getenv func(string) string) (string, error) {
	if p := getenv(PasswordEnv(id)); p != "" {
		return p, nil
	}
	// Only config.DeployEnv.AllowsDerivedSecrets (dev, development, local, test, ci) may derive the password.
	// Production, an unset deploy env and an unknown value need the Secret.
	if env, err := config.ParseDeployEnv(deployEnv); err != nil || !env.AllowsDerivedSecrets() {
		return "", fmt.Errorf("%w: set %s (Helm: plugins.db secret), required when app.deploy_env is %q",
			ErrNoPassword, PasswordEnv(id), deployEnv)
	}
	m := hmac.New(sha256.New, []byte("webkit-plugin-db-dev"))
	m.Write([]byte(id))
	return "dev-" + hex.EncodeToString(m.Sum(nil))[:28], nil
}

// URL returns the DSN of plugin id: env URLEnv(id) as is (it must name RoleName(id)), else mainURL with the user
// replaced by RoleName(id) and the password from Password. Host, database and TLS parameters are the main URL's.
func URL(id, mainURL, deployEnv string, getenv func(string) string) (string, error) {
	if err := ValidID(id); err != nil {
		return "", err
	}
	if u := getenv(URLEnv(id)); u != "" {
		pu, err := url.Parse(u)
		if err != nil || pu.User == nil || pu.User.Username() != RoleName(id) {
			return "", fmt.Errorf("pluginiso: %s must be a postgres:// URL logging in as %s", URLEnv(id), RoleName(id))
		}
		if config.IsProductionEnv(deployEnv) { // unknown counts as production (fail closed)
			if err := config.RequireVerifiedPostgresTLS(u); err != nil {
				return "", fmt.Errorf("pluginiso: %s: %w", URLEnv(id), err)
			}
		}
		return u, nil
	}
	if mainURL == "" {
		return "", errors.New("pluginiso: main DB URL is empty")
	}
	u, err := url.Parse(mainURL)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		return "", errors.New("pluginiso: the main DB URL must be a postgres:// URL to derive plugin DSNs (or set " + URLEnv(id) + ")")
	}
	pw, err := Password(id, deployEnv, getenv)
	if err != nil {
		return "", err
	}
	u.User = url.UserPassword(RoleName(id), pw)
	q := u.Query()
	q.Del("user")
	q.Del("password")
	q.Del("options") // a main-URL search_path or role option must not reach the plugin session
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// DefaultPoolSize is the plugin pool size when the manifest sets no limits.db_pool (Q2: 2, was 4). The core ceiling
// plugins.max_db_pool defaults to 8 (was 16): with many plugins the pools, not the core, dominate the connections.
const DefaultPoolSize = 2

// PoolOptions size one plugin pool. A plugin pool keeps no idle connection (min_conns 0) and closes idle ones after
// MaxConnIdleTime (default 2m), so a quiet plugin costs no Postgres connection; MaxConnLifetime (default 30m) gets a
// 20% jitter so the pools of many plugins and pods do not reconnect in step.
type PoolOptions struct {
	MaxConns         int32
	StatementTimeout time.Duration
	QueryExecMode    pgx.QueryExecMode
	MaxConnIdleTime  time.Duration
	MaxConnLifetime  time.Duration
	Tracer           pgx.QueryTracer // tests only: observes every query
}

// OpenPool opens the pool of plugin id on dsn and checks, before any plugin code runs, that the session is the
// plugin's own unprivileged role: the expected name, no superuser/createrole/bypassrls/replication, no membership,
// no usage on schema core. A mismatch (a DSN pointing at the app role, a role someone widened) is an error: the
// plugin is marked failed rather than run with core privileges.
func OpenPool(ctx context.Context, id, dsn string, o PoolOptions) (*pgxpool.Pool, error) {
	p, err := db.ConnectWithOptions(ctx, dsn, o.dbOptions())
	if err != nil {
		return nil, fmt.Errorf("pluginiso: plugin %s: connect as %s: %w", id, RoleName(id), err)
	}
	if err := CheckSession(ctx, p, id); err != nil {
		p.Close()
		return nil, err
	}
	return p, nil
}

// dbOptions applies the plugin pool defaults (DefaultPoolSize, 2m idle, 30m lifetime with 20% jitter, no min).
func (o PoolOptions) dbOptions() db.Options {
	if o.MaxConns <= 0 {
		o.MaxConns = DefaultPoolSize
	}
	if o.MaxConnIdleTime <= 0 {
		o.MaxConnIdleTime = 2 * time.Minute
	}
	if o.MaxConnLifetime <= 0 {
		o.MaxConnLifetime = 30 * time.Minute
	}
	return db.Options{MaxConns: o.MaxConns, MinConns: 0, StatementTimeout: o.StatementTimeout, QueryExecMode: o.QueryExecMode,
		MaxConnIdleTime: o.MaxConnIdleTime, MaxConnLifetime: o.MaxConnLifetime, LifetimeJitter: o.MaxConnLifetime / 5,
		Tracer: o.Tracer}
}

// CheckSession verifies that q runs as the isolated role of plugin id.
func CheckSession(ctx context.Context, q *pgxpool.Pool, id string) error {
	var user, sessionUser string
	var priv, member, coreUsage bool
	err := q.QueryRow(ctx, `SELECT current_user, session_user,
		  r.rolsuper OR r.rolcreaterole OR r.rolcreatedb OR r.rolreplication OR r.rolbypassrls,
		  EXISTS (SELECT 1 FROM pg_auth_members m WHERE m.member = r.oid),
		  has_schema_privilege('core', 'USAGE')
		FROM pg_roles r WHERE r.rolname = current_user`).Scan(&user, &sessionUser, &priv, &member, &coreUsage)
	if err != nil {
		return fmt.Errorf("pluginiso: plugin %s: session check: %w", id, err)
	}
	switch want := RoleName(id); {
	case user != want || sessionUser != want:
		return fmt.Errorf("pluginiso: plugin %s: session runs as %s/%s, want %s", id, sessionUser, user, want)
	case priv, member, coreUsage:
		return fmt.Errorf("pluginiso: plugin %s: role %s is privileged (attributes, membership or core usage); re-run migrate", id, want)
	}
	return nil
}
