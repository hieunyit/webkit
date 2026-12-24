package plugins

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/core/settings"
	"github.com/hieunyit/webkit/go/internal/platform/besteffort"
	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/internal/platform/httpx"
	"github.com/hieunyit/webkit/go/internal/platform/plugingate"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/etag"
)

// Audit actions of the plugin admin API (PLATFORM-EXT-PLAN §1.3, §1.9.1, §1.9.3).
const (
	ActionEnabled              = "plugin.enabled"
	ActionDisabled             = "plugin.disabled"
	ActionSettingsUpdated      = "plugin.settings_updated"
	ActionCapabilitiesApproved = "plugin.capabilities_approved"
	ActionTripped              = "plugin.tripped"
	ActionRecovered            = "plugin.recovered"
)

// Component is the core component serving /plugins (contract §6).
type Component struct {
	module.Base
	m        *Manager
	reg      module.Registry
	tx       module.TxRunner
	audit    module.Audit
	settings *settings.Service
	// ElevatedCheck reports a step-up session (wired by the app to auth.Service.IsElevated).
	ElevatedCheck func(ctx context.Context) bool
}

// NewComponent returns the /plugins component bound to m; settings serves /plugins/{id}/settings.
func NewComponent(m *Manager, s *settings.Service) *Component {
	return &Component{m: m, settings: s}
}

func (c *Component) Name() string { return "plugins" }
func (c *Component) IsCore()      {}

// AuditActions declares the plugin audit actions with their field allowlists.
func (c *Component) AuditActions() []module.AuditAction {
	return []module.AuditAction{
		module.Action(ActionEnabled, "Bật plugin", "Plugin enabled").WithFields("plugin", "previous_state"),
		module.Action(ActionDisabled, "Tắt plugin", "Plugin disabled").WithFields("plugin", "security_relevant", "previous_state"),
		module.Action(ActionSettingsUpdated, "Cập nhật cài đặt plugin", "Plugin settings updated").WithFields("plugin", "keys"),
		module.Action(ActionCapabilitiesApproved, "Duyệt năng lực plugin", "Plugin capabilities approved").
			WithFields("plugin", "capabilities_hash", "previous_hash", "approved_by", "file_sha256", "commit"),
		module.Action(ActionTripped, "Plugin bị ngắt (cầu dao)", "Plugin tripped by the circuit breaker").
			WithFields("plugin", "cause", "trip_streak", "cooldown_seconds", "auto_recover"),
		module.Action(ActionRecovered, "Plugin tự phục hồi sau cầu dao", "Plugin returned to service by the circuit breaker").
			WithFields("plugin", "trip_streak"),
		module.Action(ActionIntegrationPolicyApproved, "Duyệt chính sách tích hợp", "Integration policy approved").
			WithFields("integration", "policy_hash", "previous_hash", "widened", "used_by"),
	}
}

// SetRegistry keeps the registry (routes, permissions, settings of every plugin).
func (c *Component) SetRegistry(r module.Registry) error { c.reg = r; return nil }

// Init wires the transaction runner, audit and the plugin.tripped hook.
func (c *Component) Init(_ context.Context, d module.Deps) error {
	c.tx, c.audit = d.Tx, d.Audit
	c.m.SetHooks(Hooks{OnTrip: func(ctx context.Context, tx pgx.Tx, id string, info TripInfo) error {
		if c.audit == nil {
			return nil
		}
		return c.audit.InTx(ctx, tx, module.AuditEntry{Action: ActionTripped, TargetType: "plugin",
			Changes: map[string]any{"plugin": id, "cause": info.Cause, "trip_streak": info.Streak,
				"cooldown_seconds": int(info.Cooldown.Seconds()), "auto_recover": info.AutoRecovers}})
	}, OnRecover: func(ctx context.Context, tx pgx.Tx, id string, info TripInfo) error {
		if c.audit == nil {
			return nil
		}
		return c.audit.InTx(ctx, tx, module.AuditEntry{Action: ActionRecovered, TargetType: "plugin",
			Changes: map[string]any{"plugin": id, "trip_streak": info.Streak}})
	}, OnGitApprove: func(ctx context.Context, tx pgx.Tx, id, prev, hash, file, commit string) error {
		if c.audit == nil {
			return nil
		}
		return c.audit.InTx(ctx, tx, module.AuditEntry{Action: ActionCapabilitiesApproved, TargetType: "plugin",
			Changes: map[string]any{"plugin": id, "capabilities_hash": hash, "previous_hash": prev,
				"approved_by": "deploy", "file_sha256": file, "commit": commit}})
	}})
	return nil
}

// Routes registers the /plugins API (system:manage; writes need a step-up session and If-Match).
func (c *Component) Routes(r module.Router) {
	p := module.Require("system:manage")
	r.GET("/plugins", c.handleList, p)
	r.GET("/plugins/{plugin_id}", c.handleGet, p)
	r.POST("/plugins/{plugin_id}:enable", c.handleEnable, p, module.RequireIfMatch())
	r.POST("/plugins/{plugin_id}:disable", c.handleDisable, p, module.RequireIfMatch())
	r.POST("/plugins/{plugin_id}:approveCapabilities", c.handleApprove, p, module.RequireIfMatch())
	r.GET("/plugins/{plugin_id}/settings", c.handleGetSettings, p)
	r.PATCH("/plugins/{plugin_id}/settings", c.handlePatchSettings, p, module.MergePatch(), module.RequireIfMatch())
	// A4: integration policies (webkit.yaml plugins.integrations) and their approval.
	r.GET("/integration-policies", c.handleListIntegrations, p)
	r.POST("/integration-policies/{integration_id}:approve", c.handleApproveIntegration, p)
}

// ---- view ----

type limitsView struct {
	Tier        string  `json:"tier"`
	Concurrency int     `json:"concurrency"`
	TimeoutMS   int64   `json:"timeout_ms"`
	DBPool      int     `json:"db_pool"`
	JobWorkers  int     `json:"job_workers"`
	RateLimit   float64 `json:"rate_limit"`
	Burst       int     `json:"burst"`
}

type permView struct {
	Code           string      `json:"code"`
	Description    module.I18n `json:"description"`
	PluginDisabled bool        `json:"is_plugin_disabled"`
}

type routeView struct {
	Method        string   `json:"method"`
	Path          string   `json:"path"`
	Permissions   []string `json:"permissions"`
	Public        bool     `json:"is_public"`
	Authenticated bool     `json:"is_authenticated"`
}

type jobView struct {
	Kind     string `json:"kind"`
	Schedule string `json:"schedule"`
}

type subView struct {
	Name  string `json:"name"`
	Event string `json:"event"`
}

// View is the API Plugin object (contract §6).
type View struct {
	ID                       string               `json:"id"`
	Isolation                string               `json:"isolation"`
	ApprovalMode             string               `json:"approval_mode"`
	Tier                     string               `json:"tier"`
	Name                     module.I18n          `json:"name"`
	Description              module.I18n          `json:"description"`
	PluginVersion            string               `json:"plugin_version"`
	VersionInstalled         string               `json:"version_installed"`
	State                    string               `json:"state"`
	StateReason              string               `json:"state_reason,omitempty"`
	Enabled                  bool                 `json:"is_enabled"`
	CanDisable               bool                 `json:"is_disableable"`
	Critical                 bool                 `json:"is_critical"`
	SecurityRelevant         bool                 `json:"is_security_relevant"`
	DefaultEnabled           bool                 `json:"is_default_enabled"`
	Requires                 []string             `json:"requires"`
	RequiredBy               []string             `json:"required_by"`
	Violations               []Violation          `json:"violations,omitempty"`
	TrippedAt                *time.Time           `json:"tripped_at"`
	TrippedUntil             *time.Time           `json:"tripped_until"`
	Capabilities             module.Capabilities  `json:"capabilities"`
	CapabilitiesHash         string               `json:"capabilities_hash"`
	ApprovedCapabilities     *module.Capabilities `json:"approved_capabilities"`
	ApprovedCapabilitiesHash string               `json:"approved_capabilities_hash"`
	Limits                   limitsView           `json:"limits"`
	Permissions              []permView           `json:"permissions"`
	Routes                   []routeView          `json:"routes"`
	Jobs                     []jobView            `json:"jobs"`
	Subscriptions            []subView            `json:"subscriptions"`
	SettingsSchema           map[string]any       `json:"settings_schema"`
	UpdatedBy                *uuid.UUID           `json:"updated_by"`
	UpdatedAt                time.Time            `json:"updated_at"`
	Version                  int64                `json:"version"`
}

func (c *Component) view(id string) (*View, bool) {
	p := c.m.Get(id)
	row, hasRow := c.m.Rows()[id]
	if p == nil {
		if !hasRow {
			return nil, false
		}
		v := &View{ID: id, Name: module.I18n{"vi": id, "en": id}, Description: module.I18n{}, State: plugingate.Missing,
			Isolation: module.IsolationIsolated, ApprovalMode: module.ApprovalGit, Tier: module.TierStandard,
			Limits:           limitsView{Tier: module.TierStandard},
			VersionInstalled: row.VersionInstalled, Enabled: row.Enabled, CanDisable: true, Requires: []string{},
			RequiredBy: []string{}, Capabilities: module.Capabilities{}.Canonical(), Permissions: []permView{},
			Routes: []routeView{}, Jobs: []jobView{}, Subscriptions: []subView{}, TrippedAt: row.TrippedAt,
			ApprovedCapabilitiesHash: row.ApprovedHash, UpdatedBy: row.UpdatedBy, UpdatedAt: row.UpdatedAt, Version: row.Version}
		v.ApprovedCapabilities = decodeCaps(row.Approved)
		return v, true
	}
	man := p.Manifest
	st := c.m.State(id)
	v := &View{ID: id, Name: man.Name, Description: nonNilI18n(man.Description), PluginVersion: man.Version,
		VersionInstalled: man.Version, State: st, Enabled: man.DefaultEnabled, CanDisable: man.Disablable(),
		Critical: man.Critical, SecurityRelevant: man.SecurityRelevant, DefaultEnabled: man.DefaultEnabled,
		Requires: nonNilStrings(man.Requires), RequiredBy: c.m.RequiredBy(id),
		Capabilities: man.Capabilities.Canonical(), CapabilitiesHash: p.Hash, ApprovedCapabilitiesHash: p.Hash,
		Isolation: man.EffectiveIsolation(), ApprovalMode: man.EffectiveApprovalMode(), Tier: man.EffectiveTier(),
		Limits: limitsView{Tier: p.Limits.Tier, Concurrency: p.Limits.Concurrency, TimeoutMS: p.Limits.Timeout.Milliseconds(),
			DBPool: p.Limits.DBPool, JobWorkers: p.Limits.JobWorkers, RateLimit: p.Limits.RateLimit, Burst: p.Limits.Burst},
		Permissions: []permView{}, Routes: []routeView{}, Jobs: []jobView{}, Subscriptions: []subView{}, Version: 1}
	caps := v.Capabilities
	v.ApprovedCapabilities = &caps
	if hasRow {
		v.VersionInstalled, v.Enabled, v.TrippedAt = row.VersionInstalled, row.Enabled, row.TrippedAt
		if row.State == plugingate.Tripped {
			v.TrippedUntil = row.TrippedUntil
		}
		v.ApprovedCapabilitiesHash, v.ApprovedCapabilities = row.ApprovedHash, decodeCaps(row.Approved)
		v.UpdatedBy, v.UpdatedAt, v.Version = row.UpdatedBy, row.UpdatedAt, row.Version
		if row.State == plugingate.Tripped {
			v.StateReason = row.StateReason
		}
	}
	if reason, viol := p.Failed(); reason != "" {
		v.StateReason, v.Violations = reason, viol
	}
	gated := st != plugingate.Enabled
	for _, perm := range p.Module.Permissions() {
		v.Permissions = append(v.Permissions, permView{Code: perm.Code, Description: nonNilI18n(perm.Description), PluginDisabled: gated})
	}
	for _, ri := range c.reg.Routes {
		if ri.Module != id {
			continue
		}
		v.Routes = append(v.Routes, routeView{Method: ri.Method, Path: ri.Path, Permissions: nonNilStrings(ri.Spec.Perms),
			Public: ri.Spec.Public, Authenticated: ri.Spec.Authenticated})
	}
	for _, j := range p.Module.Jobs() {
		v.Jobs = append(v.Jobs, jobView{Kind: j.Name, Schedule: j.Schedule})
	}
	for _, s := range p.Module.Events() {
		v.Subscriptions = append(v.Subscriptions, subView{Name: s.Name, Event: s.Event})
	}
	v.SettingsSchema = settingsSchema(id, p.Module.Settings())
	return v, true
}

func decodeCaps(raw json.RawMessage) *module.Capabilities {
	if len(raw) == 0 {
		return nil
	}
	var c module.Capabilities
	if json.Unmarshal(raw, &c) != nil {
		return nil
	}
	c = c.Canonical()
	return &c
}

func nonNilStrings(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}

func nonNilI18n(v module.I18n) module.I18n {
	if v == nil {
		return module.I18n{}
	}
	return v
}

// settingsSchema builds the JSON Schema object of a plugin's settings (UI form): one property per SettingDef, keyed
// by the key without "<id>.".
func settingsSchema(id string, defs []module.SettingDef) map[string]any {
	if len(defs) == 0 {
		return nil
	}
	props := map[string]any{}
	for _, d := range defs {
		var s map[string]any
		if len(d.Schema) > 0 {
			_ = json.Unmarshal(d.Schema, &s) // decode-ignored: schema declared in code; an invalid one renders as empty
		}
		if s == nil {
			s = map[string]any{}
		}
		if en := d.Label["en"]; en != "" {
			s["title"] = en
		}
		if len(d.Label) > 0 {
			s["x-label"] = d.Label
		}
		if len(d.Default) > 0 {
			var def any
			if json.Unmarshal(d.Default, &def) == nil {
				s["default"] = def
			}
		}
		props[strings.TrimPrefix(d.Key, id+".")] = s
	}
	return map[string]any{"type": "object", "properties": props, "additionalProperties": false}
}

// ---- handlers ----

func (c *Component) handleList(w http.ResponseWriter, r *http.Request) {
	ids := slices.Clone(c.m.order)
	for id, row := range c.m.Rows() {
		if c.m.Get(id) == nil && row.State == plugingate.Missing {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	items := make([]*View, 0, len(ids))
	for _, id := range ids {
		if v, ok := c.view(id); ok {
			items = append(items, v)
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, http.StatusOK, map[string]any{"items": items})
}

func (c *Component) handleGet(w http.ResponseWriter, r *http.Request) {
	v, ok := c.view(chi.URLParam(r, "plugin_id"))
	if !ok {
		httpx.Fail(w, r, apierr.NotFound())
		return
	}
	c.writeView(w, http.StatusOK, v)
}

func (c *Component) writeView(w http.ResponseWriter, status int, v *View) {
	etag.Set(w, v.Version)
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, status, v)
}

func (c *Component) elevated(ctx context.Context) bool {
	return c.ElevatedCheck == nil || c.ElevatedCheck(ctx)
}

// write runs fn on the locked row (If-Match checked against row.version) in one transaction with its audit entry.
func (c *Component) write(w http.ResponseWriter, r *http.Request, fn func(ctx context.Context, tx pgx.Tx, p *Plugin, row Row) error) {
	id := chi.URLParam(r, "plugin_id")
	p := c.m.Get(id)
	if p == nil {
		httpx.Fail(w, r, apierr.NotFound())
		return
	}
	if !c.elevated(r.Context()) {
		httpx.Fail(w, r, apierr.ReauthenticationRequired())
		return
	}
	if c.m.db == nil || c.tx == nil {
		httpx.Fail(w, r, apierr.Internal(errNoDB))
		return
	}
	var updated Row
	err := c.tx.WithTx(r.Context(), func(tx pgx.Tx) error {
		// One plugin state change at a time cluster-wide: enable/disable read other plugins' rows (requires /
		// required_by), so two pods enabling A and disabling its dependency B concurrently must not both pass
		// (P6, EXTERNAL-6 7). The rows they read are also locked FOR UPDATE (lockedStates).
		if _, err := tx.Exec(r.Context(), `INSERT INTO core.locks (name) VALUES ('plugins.state') ON CONFLICT (name) DO UPDATE SET name = EXCLUDED.name`); err != nil {
			return err
		}
		row, err := scanRow(tx.QueryRow(r.Context(), `SELECT `+rowCols+` FROM core.plugins WHERE id=$1 FOR UPDATE`, id))
		if errors.Is(err, pgx.ErrNoRows) {
			return apierr.NotFound()
		}
		if err != nil {
			return err
		}
		if err := etag.CheckIfMatch(r, row.Version); err != nil {
			return err
		}
		if err := fn(r.Context(), tx, p, row); err != nil {
			return err
		}
		if err := c.m.applyPluginRead(r.Context(), tx); err != nil { // R1: plugin_read follows enable/disable/approval
			return err
		}
		updated, err = scanRow(tx.QueryRow(r.Context(), `SELECT `+rowCols+` FROM core.plugins WHERE id=$1`, id))
		return err
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	c.m.setRow(updated)
	if updated.State != plugingate.Tripped {
		p.rt.resetBreaker()
	}
	v, _ := c.view(id)
	c.writeView(w, http.StatusOK, v)
}

func actorID(ctx context.Context) *uuid.UUID {
	if a, ok := module.ActorFrom(ctx); ok && a.ID != uuid.Nil {
		id := a.ID
		return &id
	}
	return nil
}

// lockedStates returns the API state of each plugin id from its core.plugins row locked FOR UPDATE in tx (ids in
// sorted order, so concurrent writers lock in the same order). A plugin that is not compiled into this build is
// missing; a compiled plugin without a row yet is evaluated from its manifest default.
func (c *Component) lockedStates(ctx context.Context, tx pgx.Tx, ids []string) (map[string]string, error) {
	out := map[string]string{}
	if len(ids) == 0 {
		return out, nil
	}
	sorted := slices.Clone(ids)
	slices.Sort(sorted)
	rows, err := tx.Query(ctx, `SELECT `+rowCols+` FROM core.plugins WHERE id = ANY($1) ORDER BY id FOR UPDATE`, sorted)
	if err != nil {
		return nil, err
	}
	found := map[string]Row{}
	for rows.Next() {
		r, err := scanRow(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		found[r.ID] = r
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, id := range sorted {
		q := c.m.Get(id)
		if q == nil {
			out[id] = plugingate.Missing
			continue
		}
		r, ok := found[id]
		out[id] = c.m.stateFromRow(q, r, ok)
	}
	return out, nil
}

func (c *Component) auditInTx(ctx context.Context, tx pgx.Tx, action string, changes map[string]any) error {
	if c.audit == nil {
		return nil
	}
	return c.audit.InTx(ctx, tx, module.AuditEntry{Action: action, TargetType: "plugin", Changes: changes})
}

func (c *Component) handleEnable(w http.ResponseWriter, r *http.Request) {
	c.write(w, r, func(ctx context.Context, tx pgx.Tx, p *Plugin, row Row) error {
		if reason, _ := p.Failed(); reason != "" {
			return apierr.New(apierr.CodePluginFailed).With("plugin", p.ID).With("state_reason", reason)
		}
		if row.State == plugingate.PendingApproval || row.ApprovedHash != p.Hash {
			return apierr.New(apierr.CodeCapabilityNotApproved).With("plugin", p.ID).With("capabilities_hash", p.Hash)
		}
		// Requirements are read from their rows locked in this transaction, not from the gate cache (multi-pod).
		states, err := c.lockedStates(ctx, tx, p.Manifest.Requires)
		if err != nil {
			return err
		}
		missing := []string{}
		for _, req := range p.Manifest.Requires {
			if states[req] != plugingate.Enabled {
				missing = append(missing, req)
			}
		}
		if len(missing) > 0 {
			return apierr.New(apierr.CodeDependencyDisabled).With("missing", missing)
		}
		prev := c.m.stateFromRow(p, row, true)
		if _, err := tx.Exec(ctx, `UPDATE core.plugins SET enabled=true, state='active', state_reason='', tripped_at=NULL,
			tripped_until=NULL, trip_streak=0, updated_by=$2, updated_at=now(), version=version+1 WHERE id=$1`, p.ID, actorID(ctx)); err != nil {
			return err
		}
		return c.auditInTx(ctx, tx, ActionEnabled, map[string]any{"plugin": p.ID, "previous_state": prev})
	})
}

func (c *Component) handleDisable(w http.ResponseWriter, r *http.Request) {
	c.write(w, r, func(ctx context.Context, tx pgx.Tx, p *Plugin, row Row) error {
		if !p.Manifest.Disablable() {
			return apierr.New(apierr.CodePluginCannotDisable).With("plugin", p.ID)
		}
		// Dependents are read from their rows locked in this transaction (State == enabled, not the enabled flag:
		// a tripped or pending dependent does not block, and cannot be enabled again while this one is off).
		dependents := c.m.RequiredBy(p.ID)
		states, err := c.lockedStates(ctx, tx, dependents)
		if err != nil {
			return err
		}
		users := []string{}
		for _, o := range dependents {
			if states[o] == plugingate.Enabled {
				users = append(users, o)
			}
		}
		if len(users) > 0 {
			return apierr.New(apierr.CodePluginRequiredBy).With("required_by", users)
		}
		// A manual disable ends a breaker trip (state back to active, enabled=false): the operator's decision is
		// permanent and must never be undone by an automatic recovery.
		if _, err := tx.Exec(ctx, `UPDATE core.plugins SET enabled=false, updated_by=$2, updated_at=now(),
			state=CASE WHEN state='tripped' THEN 'active' ELSE state END,
			state_reason=CASE WHEN state='tripped' THEN '' ELSE state_reason END,
			tripped_at=NULL, tripped_until=NULL, trip_streak=0, version=version+1 WHERE id=$1`, p.ID, actorID(ctx)); err != nil {
			return err
		}
		return c.auditInTx(ctx, tx, ActionDisabled, map[string]any{"plugin": p.ID, "security_relevant": p.Manifest.SecurityRelevant,
			"previous_state": c.m.stateFromRow(p, row, true)}) // tripped when the disable ended a breaker trip
	})
}

func (c *Component) handleApprove(w http.ResponseWriter, r *http.Request) {
	var body struct {
		CapabilitiesHash string `json:"capabilities_hash"`
	}
	if err := httpx.Decode(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	// Approving a capability set grants the plugin code new reach (core_read views such as users_contact, egress,
	// secrets): super admins only, in an elevated session (c.write), like granting super_admin (P6, EXTERNAL-6 7).
	if a, _ := module.ActorFrom(r.Context()); a.SubjectType != "user" || !a.Super {
		httpx.Fail(w, r, apierr.RoleRequired("super_admin"))
		return
	}
	c.write(w, r, func(ctx context.Context, tx pgx.Tx, p *Plugin, row Row) error {
		if p.Manifest.EffectiveIsolation() == module.IsolationTrusted {
			// R1: a trusted plugin is approved only by a deploy whose plugins.capabilities.json matches (CODEOWNERS).
			return apierr.New(apierr.CodeCapabilityNotApproved).With("plugin", p.ID).With("capabilities_hash", p.Hash).
				With("approval_mode", module.ApprovalGit)
		}
		if body.CapabilitiesHash != p.Hash {
			return apierr.New(apierr.CodeCapabilityHashMismatch).With("capabilities_hash", p.Hash)
		}
		caps, _ := json.Marshal(p.Manifest.Capabilities.Canonical())
		state := row.State
		if state == plugingate.PendingApproval {
			state = dbActive
		}
		if _, err := tx.Exec(ctx, `UPDATE core.plugins SET approved_capabilities_hash=$2, approved_capabilities=$3,
			state=$4, updated_by=$5, updated_at=now(), version=version+1 WHERE id=$1`,
			p.ID, p.Hash, caps, state, actorID(ctx)); err != nil {
			return err
		}
		return c.auditInTx(ctx, tx, ActionCapabilitiesApproved, map[string]any{"plugin": p.ID,
			"capabilities_hash": p.Hash, "previous_hash": row.ApprovedHash})
	})
}

// ---- settings ----

// isSecret: settings marked x-secret, writeOnly or format password are environment-only (SEC-06).
func isSecret(schema []byte) bool { return settings.IsSecretSchema(schema) }

func (c *Component) pluginSettings(w http.ResponseWriter, r *http.Request) (*Plugin, []module.SettingDef, bool) {
	p := c.m.Get(chi.URLParam(r, "plugin_id"))
	if p == nil || c.settings == nil {
		httpx.Fail(w, r, apierr.NotFound())
		return nil, nil, false
	}
	return p, c.settings.DefsWithPrefix(p.ID + "."), true
}

func (c *Component) settingsBody(ctx context.Context, p *Plugin, defs []module.SettingDef) (map[string]any, error) {
	values := map[string]any{}
	for _, d := range defs {
		if isSecret(d.Schema) {
			continue
		}
		raw, err := c.settings.Get(ctx, d.Key)
		if err != nil {
			return nil, err
		}
		values[strings.TrimPrefix(d.Key, p.ID+".")] = besteffort.Decode[any](ctx, "plugin.setting", raw, "plugin", p.ID)
	}
	return values, nil
}

func (c *Component) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	p, defs, ok := c.pluginSettings(w, r)
	if !ok {
		return
	}
	values, err := c.settingsBody(r.Context(), p, defs)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	ver := c.settings.Version(r.Context())
	etag.Set(w, ver)
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, http.StatusOK, map[string]any{"values": values, "version": ver})
}

func (c *Component) handlePatchSettings(w http.ResponseWriter, r *http.Request) {
	p, defs, ok := c.pluginSettings(w, r)
	if !ok {
		return
	}
	if !c.elevated(r.Context()) {
		httpx.Fail(w, r, apierr.ReauthenticationRequired())
		return
	}
	var patch map[string]any
	if err := httpx.DecodeMergePatch(r, &patch); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	cur := c.settings.Version(r.Context())
	if err := etag.CheckIfMatch(r, cur); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	byKey := map[string]module.SettingDef{}
	for _, d := range defs {
		byKey[strings.TrimPrefix(d.Key, p.ID+".")] = d
	}
	var ferrs []apierr.FieldError
	values := map[string]json.RawMessage{}
	keys := []string{}
	for k, v := range patch {
		ptr := "/" + k
		d, known := byKey[k]
		switch {
		case !known:
			ferrs = append(ferrs, apierr.Field(ptr, apierr.FieldUnknownField, "Unknown setting"))
			continue
		case isSecret(d.Schema):
			ferrs = append(ferrs, apierr.Field(ptr, "secret_env_only", "Secrets are set through environment variables only"))
			continue
		}
		raw, errs, err := c.settings.MergeAndValidate(r.Context(), ptr, d.Key, v)
		if err != nil {
			httpx.Fail(w, r, err)
			return
		}
		if len(errs) > 0 {
			ferrs = append(ferrs, errs...)
			continue
		}
		values[d.Key] = raw
		keys = append(keys, k)
	}
	if len(ferrs) > 0 {
		httpx.Fail(w, r, apierr.Validation(ferrs...))
		return
	}
	sort.Strings(keys)
	ver, err := c.settings.Store(r.Context(), cur, values, func(tx pgx.Tx) error {
		return c.auditInTx(r.Context(), tx, ActionSettingsUpdated, map[string]any{"plugin": p.ID, "keys": keys})
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	body, err := c.settingsBody(r.Context(), p, defs)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	etag.Set(w, ver)
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, http.StatusOK, map[string]any{"values": body, "version": ver})
}
