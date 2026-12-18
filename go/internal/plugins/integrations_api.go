package plugins

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/internal/platform/httpx"
	"github.com/hieunyit/webkit/go/module"
)

// ActionIntegrationPolicyApproved is the audit action of an integration policy approval (A4).
const ActionIntegrationPolicyApproved = "plugin.integration_policy_approved"

// IntegrationView is the API IntegrationPolicyStatus object (GET /integration-policies).
type IntegrationView struct {
	ID              string             `json:"id"`
	Status          string             `json:"status"` // approved | pending | unapproved
	IsConfigured    bool               `json:"is_configured"`
	Policy          *IntegrationPolicy `json:"policy"`          // current configuration (nil when no longer configured)
	PolicyHash      string             `json:"policy_hash"`     // what an approval pins ("" when not configured)
	ApprovedPolicy  *IntegrationPolicy `json:"approved_policy"` // nil when never approved
	ApprovedHash    string             `json:"approved_policy_hash"`
	EffectivePolicy *IntegrationPolicy `json:"effective_policy"` // what plugins use now (nil = nothing)
	Changes         []PolicyChange     `json:"changes"`          // current against approved
	UsedBy          []string           `json:"used_by"`
	ApprovedBy      *uuid.UUID         `json:"approved_by"`
	ApprovedAt      *time.Time         `json:"approved_at"`
}

// IntegrationView returns the API view of integration id (ok false when it is neither configured nor approved).
func (m *Manager) IntegrationView(id string) (*IntegrationView, bool) {
	cur, approved, eff, usable := m.IntegrationState(id)
	row, hasRow := m.IntegrationRow(id)
	m.mu.RLock()
	_, configured := m.integrations[id]
	m.mu.RUnlock()
	if !configured && !hasRow {
		return nil, false
	}
	v := &IntegrationView{ID: id, IsConfigured: configured, Changes: []PolicyChange{}, UsedBy: nonNilStrings(m.IntegrationUsers(id))}
	if configured {
		c := cur.Canonical()
		v.Policy, v.PolicyHash = &c, c.Hash()
	}
	if hasRow {
		v.ApprovedHash, v.ApprovedBy = row.Hash, row.ApprovedBy
		at := row.ApprovedAt
		v.ApprovedAt = &at
		v.ApprovedPolicy = approved
	}
	if usable {
		v.EffectivePolicy = &eff
	}
	switch {
	case !configured || approved == nil: // not configured any more, never approved, or an unreadable approval
		v.Status = IntegrationUnapproved
	case eff.Hash() == v.PolicyHash:
		v.Status = IntegrationApproved
	default:
		v.Status = IntegrationPending
	}
	if configured && approved != nil {
		v.Changes = PolicyChanges(*approved, cur)
	}
	return v, true
}

func (c *Component) handleListIntegrations(w http.ResponseWriter, r *http.Request) {
	items := []*IntegrationView{}
	for _, id := range c.m.IntegrationIDs() {
		if v, ok := c.m.IntegrationView(id); ok {
			items = append(items, v)
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, http.StatusOK, map[string]any{"items": items})
}

// handleApproveIntegration approves the current policy of an integration (super admin, elevated session). The body
// pins the policy_hash the administrator reviewed: a configuration that changed since is refused (409).
func (c *Component) handleApproveIntegration(w http.ResponseWriter, r *http.Request) {
	var body struct {
		PolicyHash string `json:"policy_hash"`
	}
	if err := httpx.Decode(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if a, _ := module.ActorFrom(r.Context()); a.SubjectType != "user" || !a.Super {
		httpx.Fail(w, r, apierr.RoleRequired("super_admin"))
		return
	}
	if !c.elevated(r.Context()) {
		httpx.Fail(w, r, apierr.ReauthenticationRequired())
		return
	}
	id := chi.URLParam(r, "integration_id")
	c.m.mu.RLock()
	cur, configured := c.m.integrations[id]
	c.m.mu.RUnlock()
	if !configured {
		httpx.Fail(w, r, apierr.NotFound())
		return
	}
	if c.m.db == nil || c.tx == nil {
		httpx.Fail(w, r, apierr.Internal(errNoDB))
		return
	}
	cur = cur.Canonical()
	hash := cur.Hash()
	if body.PolicyHash != hash {
		httpx.Fail(w, r, apierr.New(apierr.CodeCapabilityHashMismatch).With("policy_hash", hash))
		return
	}
	policy, _ := json.Marshal(cur)
	var updated IntegrationRow
	err := c.tx.WithTx(r.Context(), func(tx pgx.Tx) error {
		ctx := r.Context()
		var prev string
		err := tx.QueryRow(ctx, `SELECT approved_policy_hash FROM core.plugin_integrations WHERE id=$1 FOR UPDATE`, id).Scan(&prev)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		var changes []PolicyChange
		if prevRow, ok := c.m.IntegrationRow(id); ok {
			var ap IntegrationPolicy
			if json.Unmarshal(prevRow.Policy, &ap) == nil {
				changes = PolicyChanges(ap, cur)
			}
		}
		if err := tx.QueryRow(ctx, `INSERT INTO core.plugin_integrations (id, approved_policy_hash, approved_policy, approved_by)
			VALUES ($1, $2, $3, $4)
			ON CONFLICT (id) DO UPDATE SET approved_policy_hash=EXCLUDED.approved_policy_hash,
				approved_policy=EXCLUDED.approved_policy, approved_by=EXCLUDED.approved_by, approved_at=now(),
				version=core.plugin_integrations.version+1
			RETURNING `+integrationCols, id, hash, policy, actorID(ctx)).Scan(&updated.ID, &updated.Hash, &updated.Policy,
			&updated.ApprovedBy, &updated.ApprovedAt, &updated.Version); err != nil {
			return err
		}
		return c.auditIntegration(ctx, tx, id, hash, prev, changes)
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	c.m.mu.Lock()
	if c.m.integrationRows == nil {
		c.m.integrationRows = map[string]IntegrationRow{}
	}
	c.m.integrationRows[id] = updated
	c.m.mu.Unlock()
	v, _ := c.m.IntegrationView(id)
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, http.StatusOK, v)
}

func (c *Component) auditIntegration(ctx context.Context, tx pgx.Tx, id, hash, prev string, changes []PolicyChange) error {
	if c.audit == nil {
		return nil
	}
	widened := []string{}
	for _, ch := range changes {
		if ch.Kind == "widen" {
			widened = append(widened, ch.Field+" "+ch.Value)
		}
	}
	return c.audit.InTx(ctx, tx, module.AuditEntry{Action: ActionIntegrationPolicyApproved, TargetType: "integration",
		Changes: map[string]any{"integration": id, "policy_hash": hash, "previous_hash": prev, "widened": widened,
			"used_by": nonNilStrings(c.m.IntegrationUsers(id))}})
}
