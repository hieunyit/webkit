package pluginiso

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hieunyit/webkit/go/internal/platform/actorctx"
	"github.com/hieunyit/webkit/go/internal/platform/metrics"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/db"
)

// PluginAuditor is implemented by the core audit service (audit.Service.InTxPlugin).
type PluginAuditor interface {
	InTxPlugin(ctx context.Context, tx pgx.Tx, plugin string, e module.AuditEntry) error
}

// Events is module.Events for one plugin: core_api.publish_event in the caller's transaction (tx nil: its own
// transaction on the plugin pool).
type Events struct {
	ID   string
	Pool *pgxpool.Pool
	// Batch is SetBatchHandler of the core jobs service, as a func (P7: no field points at a core service); the Go
	// wrapper (plugins capEvents) has already checked that the subscription is the plugin's own.
	Batch func(name string, size, maxAttempts int, fn func(context.Context, []module.Event) error)
}

// SetBatchHandler forwards a batch handler of the plugin's own subscription to the core dispatcher (P5).
func (ev Events) SetBatchHandler(name string, size, maxAttempts int, fn func(context.Context, []module.Event) error) {
	if ev.Batch != nil {
		ev.Batch(name, size, maxAttempts, fn)
	}
}

func (ev Events) Publish(ctx context.Context, tx pgx.Tx, eventType string, data any) error {
	if eventType == "" {
		return errors.New("event type is required")
	}
	raw := []byte("{}")
	if data != nil {
		b, err := json.Marshal(data)
		if err != nil {
			return fmt.Errorf("marshal event data: %w", err)
		}
		raw = b
	}
	run := func(t pgx.Tx) error {
		_, err := t.Exec(ctx, `SELECT core_api.publish_event($1, $2, $3)`, db.NewID(), eventType, string(raw))
		return err
	}
	if tx != nil {
		return run(tx)
	}
	return pgx.BeginFunc(ctx, ev.Pool, run)
}

// Jobs is module.Jobs for one plugin: core_api.enqueue_job in the caller's transaction (tx nil: its own transaction
// on the plugin pool).
type Jobs struct {
	ID   string
	Pool *pgxpool.Pool
}

func (j Jobs) Enqueue(ctx context.Context, tx pgx.Tx, r module.EnqueueRequest) error {
	if r.Name == "" {
		return errors.New("job name is required")
	}
	payload := []byte("{}")
	if r.Payload != nil {
		b, err := json.Marshal(r.Payload)
		if err != nil {
			return fmt.Errorf("marshal job payload: %w", err)
		}
		payload = b
	}
	var runAt any
	if !r.RunAt.IsZero() {
		runAt = r.RunAt.UTC()
	}
	var key, createdBy any
	if r.Key != "" {
		key = r.Key
	}
	if a, ok := actorctx.From(ctx); ok && a.ID != uuid.Nil { // P7: the actor the core authenticated, not the plugin's
		createdBy = a.ID
	}
	run := func(t pgx.Tx) error {
		_, err := t.Exec(ctx, `SELECT core_api.enqueue_job($1, $2, $3, $4, $5, $6)`, db.NewID(), r.Name, string(payload), runAt, key, createdBy)
		return err
	}
	if tx != nil {
		return run(tx)
	}
	return pgx.BeginFunc(ctx, j.Pool, run)
}

// Users is module.UserReader for one plugin over core_api.users_public (capability core_read: users_public). It
// returns id, name and status only: e-mail and locale are not part of the public view. With Contact (core_read:
// users_contact, P5) it reads core_api.users_contact, which adds the e-mail of a UserRef.
type Users struct {
	Pool    *pgxpool.Pool
	Contact bool
	// Caps, when set, returns the effective core_read list on every call (P7, review H3): users_contact picks the
	// contact view, users_public the public one, neither is a PermissionError.
	Caps func() []string
}

func (u Users) query(where string) (string, error) {
	contact, public := u.Contact, true
	if u.Caps != nil {
		c := u.Caps()
		contact, public = slices.Contains(c, "users_contact"), slices.Contains(c, "users_public")
	}
	switch {
	case contact:
		return `SELECT id, name, status, email FROM core_api.users_contact WHERE ` + where, nil
	case public:
		return `SELECT id, name, status, '' FROM core_api.users_public WHERE ` + where, nil
	}
	return "", &module.PermissionError{Permission: "core_read:users_public"}
}

func (u Users) Get(ctx context.Context, id uuid.UUID) (*module.User, error) {
	q, err := u.query(`id = $1`)
	if err != nil {
		return nil, err
	}
	var out module.User
	err = u.Pool.QueryRow(ctx, q, id).Scan(&out.ID, &out.Name, &out.Status, &out.Email)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, module.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func (u Users) GetMany(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]*module.User, error) {
	out := make(map[uuid.UUID]*module.User, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	q, err := u.query(`id = ANY($1)`)
	if err != nil {
		return nil, err
	}
	rows, err := u.Pool.Query(ctx, q, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var x module.User
		if err := rows.Scan(&x.ID, &x.Name, &x.Status, &x.Email); err != nil {
			return nil, err
		}
		out[x.ID] = &x
	}
	return out, rows.Err()
}

// Notify is module.Notifier for one plugin: core_api.notify_send in the caller's transaction (tx nil: its own
// transaction on the plugin pool). Without capabilities.notify every send is refused (PermissionError) before the
// database refuses it too.
type Notify struct {
	ID      string
	Pool    *pgxpool.Pool
	Enabled bool
	// EnabledFn, when set, replaces Enabled with the effective capabilities.notify on every call (P7, review H3).
	EnabledFn func() bool
}

// ErrNotifyLink: a plugin notification link must be a relative path of the app (SEC-26).
var ErrNotifyLink = errors.New("pluginiso: notification link must be a relative path of the app")

func (n Notify) Send(ctx context.Context, tx pgx.Tx, x module.Notification) error {
	if !n.Enabled && (n.EnabledFn == nil || !n.EnabledFn()) {
		metrics.PluginNotifications.WithLabelValues(n.ID, "denied").Inc()
		return &module.PermissionError{Permission: "capabilities.notify"}
	}
	if !strings.HasPrefix(x.Type, n.ID+".") {
		metrics.PluginNotifications.WithLabelValues(n.ID, "denied").Inc()
		return &module.PermissionError{Permission: "notification type " + n.ID + ".*"}
	}
	if l := x.Link; l != "" && (!strings.HasPrefix(l, "/") || strings.HasPrefix(l, "//") || strings.ContainsAny(l, "\\ \t\r\n")) {
		metrics.PluginNotifications.WithLabelValues(n.ID, "denied").Inc()
		return ErrNotifyLink
	}
	enc := func(v any) (string, error) {
		if v == nil {
			return "{}", nil
		}
		b, err := json.Marshal(v)
		return string(b), err
	}
	title, err := enc(x.Title)
	if err != nil {
		return err
	}
	body, err := enc(x.Body)
	if err != nil {
		return err
	}
	data, err := enc(x.Data)
	if err != nil {
		return err
	}
	run := func(t pgx.Tx) error {
		_, err := t.Exec(ctx, `SELECT core_api.notify_send($1, $2, $3, $4, $5, $6)`, x.UserID, x.Type, title, body, x.Link, data)
		return err
	}
	if tx != nil {
		err = run(tx)
	} else {
		err = pgx.BeginFunc(ctx, n.Pool, run)
	}
	outcome := "queued"
	if err != nil {
		outcome = "error"
	}
	metrics.PluginNotifications.WithLabelValues(n.ID, outcome).Inc()
	return err
}
