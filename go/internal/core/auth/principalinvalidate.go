package auth

import (
	"context"
	"log/slog"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// principalTables are the tables an entry of PrincipalCache is computed from. A query that starts to read another one
// for a session or a permission must add it here. permissions: deleting one cascades to role_permissions.
var principalTables = []string{"users", "sessions", "roles", "permissions", "role_permissions", "role_bindings", "groups", "group_members"}

var principalWrite = regexp.MustCompile(`(?i)\b(?:UPDATE|DELETE\s+FROM|INSERT\s+INTO|MERGE\s+INTO|COPY|TRUNCATE(?:\s+TABLE)?)\s+(?:ONLY\s+)?"?core"?\."?(?:` +
	strings.Join(principalTables, "|") + `)\b`)

type writeEffect struct {
	kind writeKind
	arg  int // index of the session hash or the user id in the arguments
}

type writeKind int

const (
	dropsAll writeKind = iota // the default of every write that is not listed below
	dropsNothing
	dropsSession
	dropsUser
)

// writeEffects lists the frequent writes, by sqlc name, that need less than dropping every entry.
var writeEffects = map[string]writeEffect{
	"SessionInsert":               {kind: dropsNothing}, // a new session has no entry
	"SessionTouch":                {kind: dropsNothing}, // last_seen_at: see cachedSession
	"SessionTakeMFAAttempt":       {kind: dropsNothing}, // only active sessions are cached
	"DeleteExpiredSessions":       {kind: dropsNothing}, // entries carry expires_at
	"LoginRecord":                 {kind: dropsNothing}, // last_login_at is not cached
	"MarkInactiveWarned":          {kind: dropsNothing},
	"SessionDelete":               {kind: dropsSession, arg: 0},
	"SessionElevate":              {kind: dropsSession, arg: 1},
	"SessionMergePending":         {kind: dropsSession, arg: 1},
	"SessionDeleteForUser":        {kind: dropsUser, arg: 0},
	"SessionRevokeByPublicID":     {kind: dropsUser, arg: 0},
	"ProfileUpdate":               {kind: dropsUser, arg: 2},
	"GroupMembersDeleteIdpExcept": {kind: dropsUser, arg: 0},
	"GroupMemberInsertIdp":        {kind: dropsUser, arg: 1},
}

func sqlcName(sql string) string {
	if rest, ok := strings.CutPrefix(sql, "-- name: "); ok {
		name, _, _ := strings.Cut(rest, " ")
		return name
	}
	return ""
}

// effectOf classifies a statement; false = it does not touch principalTables.
func effectOf(sql string) (writeEffect, bool) {
	if !principalWrite.MatchString(sql) {
		return writeEffect{}, false
	}
	return writeEffects[sqlcName(sql)], true
}

// Invalidator is the pgx tracer that keeps PrincipalCache true: it sees every statement of the pool it is attached to,
// so code added later is covered without knowing about the cache. Writes are collected per connection and applied when
// the transaction is over, before the caller of Commit gets control back.
type Invalidator struct {
	c    *PrincipalCache
	log  *slog.Logger
	seen sync.Map // sql -> seenEffect; bounded by seenN: dynamic SQL must not grow it for ever
	n    atomic.Int64
}

const maxSeenSQL = 4096

type seenEffect struct {
	e  writeEffect
	ok bool
}

func NewInvalidator(c *PrincipalCache, log *slog.Logger) *Invalidator {
	return &Invalidator{c: c, log: log}
}

var (
	_ pgx.QueryTracer    = (*Invalidator)(nil)
	_ pgx.BatchTracer    = (*Invalidator)(nil)
	_ pgx.CopyFromTracer = (*Invalidator)(nil)
)

type (
	invalidatorKey struct{}
	pendingDrops   struct {
		all      bool
		sessions [][]byte
		users    []uuid.UUID
	}
)

const pendingSlot = "webkit.principal_drops" // pgconn.PgConn.CustomData: one goroutine uses a connection at a time

func (v *Invalidator) effect(sql string) (writeEffect, bool) {
	if s, ok := v.seen.Load(sql); ok {
		x := s.(seenEffect)
		return x.e, x.ok
	}
	e, ok := effectOf(sql)
	if v.n.Load() < maxSeenSQL {
		v.n.Add(1)
		v.seen.Store(sql, seenEffect{e, ok})
	}
	return e, ok
}

// note remembers what a write makes stale until the transaction ends.
func (v *Invalidator) note(conn *pgx.Conn, e writeEffect, args []any) {
	if e.kind == dropsNothing {
		return
	}
	data := conn.PgConn().CustomData()
	p, _ := data[pendingSlot].(*pendingDrops)
	if p == nil {
		p = &pendingDrops{}
		data[pendingSlot] = p
	}
	if e.arg < len(args) {
		switch x := args[e.arg].(type) {
		case []byte:
			if e.kind == dropsSession {
				p.sessions = append(p.sessions, x)
				return
			}
		case uuid.UUID:
			if e.kind == dropsUser {
				p.users = append(p.users, x)
				return
			}
		}
	}
	p.all = true
}

// settle applies the pending drops once the connection is outside a transaction. A rollback drops too: harmless. So does
// a connection lost during COMMIT, whose outcome is unknown.
func (v *Invalidator) settle(ctx context.Context, conn *pgx.Conn) {
	pc := conn.PgConn()
	p, _ := pc.CustomData()[pendingSlot].(*pendingDrops)
	if p == nil || (pc.TxStatus() != 'I' && !conn.IsClosed()) {
		return
	}
	delete(pc.CustomData(), pendingSlot)
	if err := v.c.drop(ctx, p.all, p.sessions, p.users); err != nil {
		v.log.WarnContext(ctx, "principal cache: invalidation lost, reads may be up to 5s behind", "err", err)
	}
}

type tracedWrite struct {
	e    writeEffect
	args []any
	with bool
}

func (v *Invalidator) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	if e, ok := v.effect(d.SQL); ok {
		return context.WithValue(ctx, invalidatorKey{}, &tracedWrite{e, d.Args, strings.Contains(strings.ToUpper(d.SQL), "WITH ")})
	}
	if ctx.Value(invalidatorKey{}) != nil { // ctx of an outer statement
		return context.WithValue(ctx, invalidatorKey{}, (*tracedWrite)(nil))
	}
	return ctx
}

func (v *Invalidator) TraceQueryEnd(ctx context.Context, conn *pgx.Conn, d pgx.TraceQueryEndData) {
	if w, _ := ctx.Value(invalidatorKey{}).(*tracedWrite); w != nil && (d.Err != nil || w.with || !changedNothing(d.CommandTag)) {
		v.note(conn, w.e, w.args)
	}
	v.settle(ctx, conn)
}

// changedNothing: the tag describes the whole statement only when it has no WITH part that writes.
func changedNothing(t pgconn.CommandTag) bool {
	return (t.Insert() || t.Update() || t.Delete()) && t.RowsAffected() == 0
}

func (v *Invalidator) TraceBatchStart(ctx context.Context, conn *pgx.Conn, d pgx.TraceBatchStartData) context.Context {
	for _, q := range d.Batch.QueuedQueries {
		if e, ok := v.effect(q.SQL); ok {
			v.note(conn, e, q.Arguments)
		}
	}
	return ctx
}

func (v *Invalidator) TraceBatchQuery(context.Context, *pgx.Conn, pgx.TraceBatchQueryData) {}

func (v *Invalidator) TraceBatchEnd(ctx context.Context, conn *pgx.Conn, _ pgx.TraceBatchEndData) {
	v.settle(ctx, conn)
}

func (v *Invalidator) TraceCopyFromStart(ctx context.Context, conn *pgx.Conn, d pgx.TraceCopyFromStartData) context.Context {
	if _, ok := effectOf("COPY " + d.TableName.Sanitize()); ok {
		v.note(conn, writeEffect{}, nil)
	}
	return ctx
}

func (v *Invalidator) TraceCopyFromEnd(ctx context.Context, conn *pgx.Conn, _ pgx.TraceCopyFromEndData) {
	v.settle(ctx, conn)
}
