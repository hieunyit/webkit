package backend

import (
	"context"
	"fmt"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/crud"
	"github.com/hieunyit/webkit/go/platform/db"
	apierr "github.com/hieunyit/webkit/go/platform/errors"
	"github.com/hieunyit/webkit/go/platform/etag"
	"github.com/hieunyit/webkit/go/platform/httpx"
	"github.com/hieunyit/webkit/go/platform/pagination"
	"github.com/hieunyit/webkit/go/platform/query"
	"github.com/hieunyit/webkit/go/platform/validate"
	"github.com/hieunyit/webkit/plugins/inventory/backend/store"
)

var kinds = []string{"server", "database", "cluster"} // = the oneof of resourceInput.Kind

// resourceInput is the validated part of POST /resources and of an import row (platform/validate tags).
type resourceInput struct {
	Name        string            `json:"name" validate:"trim,runes=1..120" code:"invalid_format" msg:"Name must be 1-120 characters"`
	Kind        string            `json:"kind" validate:"oneof=server|database|cluster" msg:"Invalid resource kind"`
	OwnerUserID *uuid.UUID        `json:"owner_user_id"`
	ScopeID     *uuid.UUID        `json:"scope_id"`
	Labels      map[string]string `json:"labels" validate:"labels"`
}

// listSchema is the allowlist of filterable/sortable columns for GET /resources (platform/query).
var listSchema = query.Schema{
	Fields: map[string]query.FieldSpec{
		"status":        {Column: "r.status", Kind: query.KindString, Enum: []string{"active", "archived"}},
		"kind":          {Column: "r.kind", Kind: query.KindString, Enum: kinds},
		"owner_user_id": {Column: "r.owner_user_id", Kind: query.KindUUID},
		"created_at":    {Column: "r.created_at", Kind: query.KindTime, TimeCol: true},
		"updated_at":    {Column: "r.updated_at", Kind: query.KindTime, TimeCol: true},
	},
	LabelColumn:   "r.labels",
	SearchColumns: []string{"r.name"},
	SortFields: map[string]string{
		"name": "r.name", "kind": "r.kind", "created_at": "r.created_at", "updated_at": "r.updated_at", "id": "r.id",
	},
	DefaultSort: []query.SortTerm{{Field: "created_at", Column: "r.created_at", Desc: true}},
	IDColumn:    "r.id",
	// scope=inventory.customer:<uuid> (exact scope; this module stores no scope tree).
	ScopeSQL: func(sq query.ScopeQuery, argIdx int) (string, []any, error) {
		if sq.Module != scopeModule || sq.Type != scopeKind {
			return "", nil, apierr.InvalidRequest("scope is not supported on this endpoint")
		}
		return fmt.Sprintf("r.scope_id = $%d", argIdx), []any{sq.ID}, nil
	},
}

// resourceID is the {resource_id} of an object route. Scoped(scopeOf) already answered 404 for a malformed id.
func resourceID(r *http.Request) uuid.UUID {
	id, _ := uuid.Parse(chi.URLParam(r, "resource_id"))
	return id
}

// scopeOf derives the permission scope of an object route from the stored resource (module.Scoped).
// Unknown ids yield no scope: the router then checks system-wide and the handler answers 404.
func (m *InventoryModule) scopeOf(r *http.Request) (*module.ScopeRef, error) {
	id, err := uuid.Parse(chi.URLParam(r, "resource_id"))
	if err != nil {
		return nil, apierr.NotFound()
	}
	sid, err := m.q.GetResourceScope(r.Context(), id)
	if err != nil && !db.IsNoRows(err) {
		return nil, err
	}
	return scopeRefOf(sid), nil
}

// reply writes res with its ETag (200, or 201 with Location for status 201), or the error as problem+json.
func reply(w http.ResponseWriter, r *http.Request, status int, res Resource, err error) {
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	etag.Set(w, res.Version)
	if status == http.StatusCreated {
		w.Header().Set("Location", "/api/v1/resources/"+res.ID.String())
	}
	httpx.JSON(w, status, res)
}

// ---- GET /resources (sort keys read from the db tags of Resource; unknown expand is 400) ----

func (m *InventoryModule) handleList(w http.ResponseWriter, r *http.Request) {
	src := m.listSource("resource:read")
	src.Expand = map[string]func(context.Context, []Resource) error{"owner_user": m.expandOwners}
	src.Fields = resourceFields
	pagination.ServeList(w, r, m.deps.Pages, listSchema, src)
}

// resourceFields is the ?fields= allowlist of GET /resources and GET /resources/{id} (A50): every member of
// Resource; labels.<key> selects one label.
var resourceFields = []string{"id", "name", "kind", "status", "owner_user_id", "labels", "labels.*", "version",
	"created_at", "updated_at", "scope_id", "archived_at", "archive_reason", "owner_user"}

// listSource is the list query of GET /resources narrowed to the scopes where the caller holds perm (resource:read
// for the list; the bulk actions' filter mode uses their own permission).
func (m *InventoryModule) listSource(perm string) pagination.ListSource[Resource] {
	return pagination.ListSource[Resource]{
		Prepare: func(ctx context.Context, l *pagination.List) error {
			set, err := m.deps.Authz.ScopeFilter(ctx, perm, scopeKind)
			l.AndScope(set, "r.scope_id") // permission filter inside SQL (spec 10.3)
			return err
		},
		Fetch: m.queryResources, Count: m.countResources,
	}
}

// expandOwners fills owner_user; a failing user lookup is logged and the page is served without it.
func (m *InventoryModule) expandOwners(ctx context.Context, items []Resource) error {
	if m.deps.Users == nil {
		return nil
	}
	ids := make([]uuid.UUID, 0, len(items))
	for _, it := range items {
		ids = append(ids, it.OwnerUserID)
	}
	users, err := m.deps.Users.GetMany(ctx, ids)
	if err != nil {
		m.log.Warn("expand owner_user failed", "err", err)
	}
	for i := range items {
		if u := users[items[i].OwnerUserID]; u != nil {
			items[i].OwnerRef = &userRef{ID: u.ID, Name: u.Name, Email: u.Email}
		}
	}
	return nil
}

// ---- POST /resources (scope_id checked by the router: ScopeFromBody) ----

func (m *InventoryModule) handleCreate(w http.ResponseWriter, r *http.Request) {
	var body resourceInput
	if err := httpx.Decode(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	errs := validate.Fields(&body)
	actor, _ := module.ActorFrom(r.Context())
	owner := actor.ID
	if body.OwnerUserID != nil {
		owner = *body.OwnerUserID
	} else if actor.SubjectType != "" && actor.SubjectType != "user" {
		errs = append(errs, apierr.Field("/owner_user_id", "required", "owner_user_id is required"))
	}
	if len(errs) > 0 {
		httpx.Fail(w, r, apierr.Validation(errs...))
		return
	}
	if err := m.checkOwner(r.Context(), body.OwnerUserID); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if body.Labels == nil {
		body.Labels = map[string]string{}
	}
	res, err := module.Write(r.Context(), m.deps, func(tx pgx.Tx) (Resource, *module.Change, error) {
		return m.insert(r.Context(), tx, Resource{InventoryResource: store.InventoryResource{ID: db.NewID(), Name: body.Name,
			Kind: body.Kind, OwnerUserID: owner, ScopeID: body.ScopeID, Labels: body.Labels, CreatedAt: m.now()}})
	})
	reply(w, r, http.StatusCreated, res, err)
}

// ---- GET /resources/{id} ----

func (m *InventoryModule) handleGet(w http.ResponseWriter, r *http.Request) {
	row, err := m.q.GetResource(r.Context(), resourceID(r))
	if err != nil {
		httpx.Fail(w, r, db.NotFound(err))
		return
	}
	if etag.CheckIfNoneMatch(w, r, row.Version) {
		return
	}
	pagination.ServeOne(w, r, Resource{InventoryResource: row}, pagination.One[Resource]{
		Fields: resourceFields,
		Expand: map[string]func(context.Context, []Resource) error{"owner_user": m.expandOwners},
	})
}

// ---- PATCH /resources/{id} (JSON Merge Patch; 415 and 428 answered by the router) ----

func (m *InventoryModule) handlePatch(w http.ResponseWriter, r *http.Request) {
	var patch struct { // the writable fields; crud.Apply copies the present ones onto the locked row
		Name        *string            `json:"name" validate:"trim,runes=1..120" code:"invalid_format" msg:"Name must be 1-120 characters"`
		OwnerUserID *uuid.UUID         `json:"owner_user_id"`
		Labels      map[string]*string `json:"labels" validate:"labels"`
	}
	if err := validate.DecodeMergePatch(r, &patch); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if err := m.checkOwner(r.Context(), patch.OwnerUserID); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	res, err := module.Write(r.Context(), m.deps, func(tx pgx.Tx) (Resource, *module.Change, error) {
		res, diff, err := m.rows().Update(r, tx, resourceID(r), func(next *Resource) error { return crud.Apply(next, &patch) })
		return res, change("update", res, "", diff), err // nothing changed: no version bump, no audit
	})
	reply(w, r, http.StatusOK, res, err)
}

// ---- POST /resources/{id}:archive (428 answered by the router) ----

func (m *InventoryModule) handleArchive(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Reason string `json:"reason" validate:"trim,runes=1..500" code:"invalid_format" msg:"Reason must be 1-500 characters"`
		DryRun bool   `json:"dry_run"`
	}
	if err := validate.Decode(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	archive := m.archiveEdit(body.Reason)
	res, err := module.Write(r.Context(), m.deps, func(tx pgx.Tx) (Resource, *module.Change, error) {
		if body.DryRun { // preview only: nothing is written, nothing is audited
			res, err := m.rows().Preview(r, tx, resourceID(r), archive)
			return res, nil, err
		}
		res, _, err := m.rows().Update(r, tx, resourceID(r), archive)
		return res, change("archive", res, body.Reason, map[string]any{"status": "archived"}), err
	})
	if body.DryRun && err == nil {
		httpx.JSON(w, http.StatusOK, res)
		return
	}
	reply(w, r, http.StatusOK, res, err)
}

// archiveEdit is the change of :archive (and of :batchUpdate with status archived): archived, with time and reason.
func (m *InventoryModule) archiveEdit(reason string) func(next *Resource) error {
	now := m.now()
	return func(next *Resource) error {
		if next.Status == "archived" {
			return apierr.New("inventory.already_archived")
		}
		next.Status, next.ArchivedAt, next.ArchiveReason = "archived", &now, &reason
		return nil
	}
}
