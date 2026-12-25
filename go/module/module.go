// Package module is the stable contract between the framework and modules (spec 4.1).
// It only declares types and interfaces; core packages implement them.
package module

import (
	"context"
	"io/fs"
	"time"
)

// Module is the backend contract. Name is [a-z][a-z0-9_]{1,30}: DB schema, i18n namespace, log label.
type Module interface {
	Name() string
	Permissions() []Permission
	Migrations() fs.FS // goose files at FS root, only in the module's own schema; nil = none
	Routes(r Router)   // mounted under /api/v1 after the shared middleware chain
	Jobs() []JobHandler
	Events() []Subscription
	AuditActions() []AuditAction
	Settings() []SettingDef
	Extensions() Extensions
	Init(ctx context.Context, d Deps) error
}

// Base is an embeddable no-op implementation; modules override only what they need.
type Base struct{}

func (Base) Permissions() []Permission        { return nil }
func (Base) Migrations() fs.FS                { return nil }
func (Base) Routes(Router)                    {}
func (Base) Jobs() []JobHandler               { return nil }
func (Base) Events() []Subscription           { return nil }
func (Base) AuditActions() []AuditAction      { return nil }
func (Base) Settings() []SettingDef           { return nil }
func (Base) Extensions() Extensions           { return Extensions{} }
func (Base) Init(context.Context, Deps) error { return nil }

// I18n is a multilingual string keyed by locale: {"vi": "...", "en": "..."}.
type I18n map[string]string

type Permission struct {
	Code         string // "resource:write"
	Description  I18n
	GlobalOnly   bool     // only assignable system-wide, not per scope
	DefaultRoles []string // "owner", "editor"...; super admin always has all
}

// Default role codes created by the framework (RBAC-02). Permission.DefaultRoles may use these or module-defined names.
const (
	RoleSuperAdmin = "super_admin"
	RoleOwner      = "owner"
	RoleAuditor    = "auditor"
	RoleEditor     = "editor"
	RoleViewer     = "viewer"
)

type Role struct {
	Code        string
	Name        I18n
	Permissions []string
	System      bool
}

type AuditAction struct {
	Code  string // "resource.update"
	Label I18n
	// Fields is the allowlist of AuditEntry.Changes keys recorded for this action (AUD-04/SEC-11); other keys are
	// dropped. Leave it nil for the backward-compatible default: scalar values and lists of scalars are kept (also as
	// {"before","after"} pairs), free-form nested objects are dropped and a warning is logged once per action.
	// Declare it with WithFields: module.Action("resource.update", "...", "...").WithFields("name", "status").
	Fields []string
}

// WithFields returns a copy of a with the allowlist of recorded Changes keys set (AUD-04).
func (a AuditAction) WithFields(fields ...string) AuditAction {
	a.Fields = append([]string(nil), fields...)
	if a.Fields == nil {
		a.Fields = []string{}
	}
	return a
}

type SettingDef struct {
	Key     string // "inventory.low_stock_threshold"
	Label   I18n
	Schema  []byte // JSON Schema
	Default []byte // JSON value
}

// JobHandler is a background job and/or periodic schedule. Handlers MUST be idempotent (at-least-once).
type JobHandler struct {
	Name     string // unique across modules
	Schedule string // cron expr, empty = enqueue-only
	Handle   func(ctx context.Context, j Job) error
	// Obligation marks a data-obligation job (retention, export cleanup): it keeps running while its plugin is
	// disabled, failed, tripped or pending approval (PLATFORM-EXT-PLAN §0). Ignored for non-plugin modules.
	Obligation bool
	// Timeout bounds one run: Handle's context is cancelled when it elapses, and a run that then returns an error
	// counts as a failed attempt (code handler_timeout). Handle must honour its context; Go cannot stop it otherwise.
	// 0 = the configuration key jobs.handler_timeout (default: no timeout); negative = no timeout even if it is set.
	Timeout time.Duration
	// Lease is how long a run keeps the job claimed without a renewal. The worker renews it every Lease/3 while Handle
	// runs, so a long run keeps it; a run whose replica stopped is taken over by another worker about Lease after its
	// last renewal. A short lease (e.g. 20s) suits a frequent job that must not wait minutes after a crash.
	// 0 = the configuration key jobs.lease_duration (default 5m); values under 5s are raised to 5s.
	Lease time.Duration
}

// Subscription listens to core/module events. Handlers MUST be idempotent.
type Subscription struct {
	Name   string // unique subscriber name (dedupe key with event id)
	Event  string // "user.disabled", "inventory.resource.created"
	Handle func(ctx context.Context, e Event) error
	// Timeout bounds one delivery (or one batch), with the same rules as JobHandler.Timeout.
	Timeout time.Duration
	// Unordered allows deliveries of this subscription to run in parallel with each other and with other
	// subscriptions when events.concurrency > 1. Without it a process runs one ordered delivery at a time.
	Unordered bool
}

// Registry is the snapshot of everything contributed by all components, handed to RegistryAware components.
type Registry struct {
	Modules       []Module // in Use order (core components first)
	Permissions   []Permission
	Jobs          []JobHandler
	Subscriptions []Subscription
	AuditActions  []AuditAction
	Settings      []SettingDef
	Extensions    []NamedExtensions
	Routes        []RouteInfo
}

type NamedExtensions struct {
	Module string
	Extensions
}

// Optional interfaces a component may implement.
type (
	// ServiceProvider (core components and plain modules, never plugins): fill Deps fields with implementations. Called in registration order, before any Init.
	ServiceProvider interface{ Provide(d *Deps) error }
	// RegistryAware (not plugins): receive all contributions after validation, before Init (e.g. rbac syncs permissions, jobs gets handlers).
	RegistryAware interface{ SetRegistry(r Registry) error }
	// Runner: long-running worker started after all Init; must return when ctx is cancelled.
	Runner interface {
		Run(ctx context.Context) error
	}
	// Closer: optional shutdown hook called after HTTP and Runners stopped, before the DB pool closes (reverse order).
	Closer interface {
		Close(ctx context.Context) error
	}
	// CoreComponent marks components registered with App.UseCore: schema `core`, shared migration FS.
	CoreComponent interface{ IsCore() }
)
