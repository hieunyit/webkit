package inventory

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/db"
	apierr "github.com/hieunyit/webkit/go/platform/errors"
	"github.com/hieunyit/webkit/go/platform/etag"
	"github.com/hieunyit/webkit/go/platform/httpx"
	"github.com/hieunyit/webkit/go/platform/pagination"
	"github.com/hieunyit/webkit/go/platform/query"
)

var kinds = []string{"server", "database", "cluster"}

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
			return "", nil, apierr.InvalidRequest("scope không được hỗ trợ trên endpoint này")
		}
		return fmt.Sprintf("r.scope_id = $%d", argIdx), []any{sq.ID}, nil
	},
}

// createScope is the scope a POST /resources body asks for (system-wide when scope_id is absent); the router checks
// resource:write there. The body is put back for the handler.
func createScope(r *http.Request) (*module.ScopeRef, error) {
	raw, err := io.ReadAll(http.MaxBytesReader(nil, r.Body, 1<<20))
	if err != nil {
		return nil, apierr.InvalidRequest("body không hợp lệ")
	}
	r.Body = io.NopCloser(bytes.NewReader(raw))
	var b struct {
		ScopeID *uuid.UUID `json:"scope_id"`
	}
	_ = json.Unmarshal(raw, &b) // malformed JSON is reported by the handler's own decode
	return scopeRefOf(b.ScopeID), nil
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

func (m *InventoryModule) audit(r *http.Request, tx pgx.Tx, action string, id uuid.UUID, changes map[string]any, reason string) error {
	return m.deps.Audit.InTx(r.Context(), tx, module.AuditEntry{
		Action: action, TargetType: "resource", TargetID: id, Changes: changes, Reason: reason,
	})
}

func (m *InventoryModule) publish(r *http.Request, tx pgx.Tx, typ string, res Resource) error {
	if m.deps.Events == nil {
		return nil
	}
	return m.deps.Events.Publish(r.Context(), tx, typ, map[string]any{"id": res.ID, "name": res.Name, "status": res.Status})
}

// ---- GET /resources ----

func (m *InventoryModule) handleList(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	set, err := m.deps.Authz.ScopeFilter(ctx, "resource:read", scopeKind)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	pr, err := pagination.ParseRequest(r, pagination.MaxPageSize)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	q, err := listSchema.Parse(r.URL.Query(), 1)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	where, args, next := q.WhereSQL, q.Args, q.NextArg
	and := func(cond string, a ...any) {
		if where != "" {
			where += " AND "
		}
		where += cond
		args = append(args, a...)
		next += len(a)
	}
	if cond, a := scopePredicate(set, "r.scope_id", next); cond != "" {
		and(cond, a...)
	}
	totalWhere, totalArgs := where, args // count ignores the keyset cursor

	if pr.PageToken != "" {
		cur, err := m.codec.Decode(pr.PageToken, q.FilterChecksum)
		if err != nil {
			httpx.Fail(w, r, err)
			return
		}
		vals, err := cursorValues(q.Sorts, cur)
		if err != nil {
			httpx.Fail(w, r, err)
			return
		}
		cond, a, _, err := query.KeysetCondition(q.Sorts, vals, next)
		if err != nil {
			httpx.Fail(w, r, err)
			return
		}
		and(cond, a...)
	}
	items, err := m.queryResources(ctx, where, args, q.OrderBySQL, pr.PageSize+1)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	var nextToken string
	if len(items) > pr.PageSize {
		items = items[:pr.PageSize]
		last := items[len(items)-1]
		keysVals := make([]any, len(q.Sorts))
		for i, s := range q.Sorts {
			keysVals[i] = sortValue(last, s.Field)
		}
		nextToken, err = m.codec.Encode(pagination.Cursor{Keys: keysVals, ID: last.ID.String(), FilterHash: q.FilterChecksum})
		if err != nil {
			httpx.Fail(w, r, err)
			return
		}
	}
	var total *int64
	if pr.IncludeTotal {
		n, err := m.countResources(ctx, totalWhere, totalArgs)
		if err != nil {
			httpx.Fail(w, r, err)
			return
		}
		total = &n
	}
	for _, e := range pr.Expand {
		if e != "owner_user" {
			httpx.Fail(w, r, apierr.InvalidRequest(fmt.Sprintf("expand %q không được hỗ trợ", e)))
			return
		}
		m.expandOwners(r, items)
	}
	httpx.JSON(w, http.StatusOK, pagination.NewPage(items, nextToken, total))
}

// sortValue returns the cursor value of a sort field; time values are RFC 3339 strings, ids are strings.
func sortValue(r Resource, field string) any {
	switch field {
	case "name":
		return r.Name
	case "kind":
		return r.Kind
	case "created_at":
		return r.CreatedAt.UTC().Format(time.RFC3339Nano)
	case "updated_at":
		return r.UpdatedAt.UTC().Format(time.RFC3339Nano)
	default:
		return r.ID.String()
	}
}

func cursorValues(sorts []query.SortTerm, cur pagination.Cursor) ([]any, error) {
	bad := apierr.InvalidRequest("page_token không khớp thứ tự sắp xếp")
	if len(cur.Keys) != len(sorts) {
		return nil, bad
	}
	out := make([]any, len(sorts))
	for i, s := range sorts {
		str, ok := cur.Keys[i].(string)
		if !ok {
			return nil, bad
		}
		switch s.Field {
		case "created_at", "updated_at":
			t, err := time.Parse(time.RFC3339Nano, str)
			if err != nil {
				return nil, bad
			}
			out[i] = t
		case "id":
			id, err := uuid.Parse(str)
			if err != nil {
				return nil, bad
			}
			out[i] = id
		default:
			out[i] = str
		}
	}
	return out, nil
}

func (m *InventoryModule) expandOwners(r *http.Request, items []Resource) {
	if m.deps.Users == nil || len(items) == 0 {
		return
	}
	ids := make([]uuid.UUID, 0, len(items))
	for _, it := range items {
		ids = append(ids, it.OwnerUserID)
	}
	users, err := m.deps.Users.GetMany(r.Context(), ids)
	if err != nil {
		m.log.Warn("expand owner_user failed", "err", err)
		return
	}
	for i := range items {
		if u := users[items[i].OwnerUserID]; u != nil {
			items[i].OwnerRef = &userRef{ID: u.ID, Name: u.Name, Email: u.Email}
		}
	}
}

// ---- POST /resources ----

type createBody struct {
	Name        string            `json:"name"`
	Kind        string            `json:"kind"`
	OwnerUserID *uuid.UUID        `json:"owner_user_id"`
	ScopeID     *uuid.UUID        `json:"scope_id"`
	Labels      map[string]string `json:"labels"`
}

func (m *InventoryModule) handleCreate(w http.ResponseWriter, r *http.Request) {
	var body createBody
	if err := httpx.Decode(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	body.Name = strings.TrimSpace(body.Name)
	var errs []apierr.FieldError
	if body.Name == "" || utf8.RuneCountInString(body.Name) > 120 {
		errs = append(errs, apierr.Field("/name", "invalid_format", "Tên phải từ 1-120 ký tự"))
	}
	if !contains(kinds, body.Kind) {
		errs = append(errs, apierr.Field("/kind", "not_in_enum", "Loại tài nguyên không hợp lệ"))
	}
	if err := httpx.ValidateLabels(body.Labels); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	actor, _ := module.ActorFrom(r.Context())
	owner := actor.ID
	if body.OwnerUserID != nil {
		owner = *body.OwnerUserID
	} else if actor.SubjectType != "" && actor.SubjectType != "user" {
		errs = append(errs, apierr.Field("/owner_user_id", "required", "Cần chỉ định người phụ trách"))
	}
	if len(errs) > 0 {
		httpx.Fail(w, r, apierr.Validation(errs...))
		return
	}
	if body.Labels == nil {
		body.Labels = map[string]string{}
	}
	var res Resource
	err := m.tx.WithTx(r.Context(), func(tx pgx.Tx) error {
		var err error
		res, err = insertResource(r.Context(), m.q.WithTx(tx), m.q, Resource{
			ID: db.NewID(), Name: body.Name, Kind: body.Kind, OwnerUserID: owner, ScopeID: body.ScopeID,
			Labels: body.Labels, CreatedAt: m.now(),
		})
		if err != nil {
			return err
		}
		if err := m.audit(r, tx, "resource.create", res.ID, map[string]any{
			"name": res.Name, "kind": res.Kind, "owner_user_id": res.OwnerUserID, "scope_id": res.ScopeID, "labels": res.Labels,
		}, ""); err != nil {
			return err
		}
		return m.publish(r, tx, "inventory.resource.created", res)
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	etag.Set(w, res.Version)
	httpx.Created(w, "/api/v1/resources/"+res.ID.String(), res)
}

// ---- GET /resources/{id} ----

func (m *InventoryModule) handleGet(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "resource_id"))
	if err != nil {
		httpx.Fail(w, r, apierr.NotFound())
		return
	}
	res, err := getResource(r.Context(), m.q, id, false)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if etag.CheckIfNoneMatch(w, r, res.Version) {
		return
	}
	items := []Resource{res}
	m.expandOwners(r, items)
	httpx.JSON(w, http.StatusOK, items[0])
}

// ---- PATCH /resources/{id} (JSON Merge Patch) ----

func (m *InventoryModule) handlePatch(w http.ResponseWriter, r *http.Request) {
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/merge-patch+json" {
		httpx.Fail(w, r, apierr.UnsupportedMediaType())
		return
	}
	if strings.TrimSpace(r.Header.Get("If-Match")) == "" {
		httpx.Fail(w, r, apierr.IfMatchRequired())
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "resource_id"))
	if err != nil {
		httpx.Fail(w, r, apierr.NotFound())
		return
	}
	var patch struct {
		Name        *string            `json:"name"`
		OwnerUserID *uuid.UUID         `json:"owner_user_id"`
		Labels      map[string]*string `json:"labels"`
	}
	if err := httpx.DecodeMergePatch(r, &patch); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	var errs []apierr.FieldError
	if patch.Name != nil {
		n := strings.TrimSpace(*patch.Name)
		patch.Name = &n
		if n == "" || utf8.RuneCountInString(n) > 120 {
			errs = append(errs, apierr.Field("/name", "invalid_format", "Tên phải từ 1-120 ký tự"))
		}
	}
	add := map[string]string{}
	for k, v := range patch.Labels {
		if v != nil {
			add[k] = *v
		}
	}
	if err := httpx.ValidateLabels(add); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if len(errs) > 0 {
		httpx.Fail(w, r, apierr.Validation(errs...))
		return
	}

	var res Resource
	err = m.tx.WithTx(r.Context(), func(tx pgx.Tx) error {
		cur, err := getResource(r.Context(), m.q.WithTx(tx), id, true) // row lock: concurrent PATCHes serialize
		if err != nil {
			return err
		}
		if err := etag.CheckIfMatch(r, cur.Version); err != nil {
			return err
		}
		next, before, after := cur, map[string]any{}, map[string]any{}
		next.Labels = make(map[string]string, len(cur.Labels))
		for k, v := range cur.Labels {
			next.Labels[k] = v
		}
		if patch.Name != nil && *patch.Name != cur.Name {
			next.Name = *patch.Name
			before["name"], after["name"] = cur.Name, next.Name
		}
		if patch.OwnerUserID != nil && *patch.OwnerUserID != cur.OwnerUserID {
			next.OwnerUserID = *patch.OwnerUserID
			before["owner_user_id"], after["owner_user_id"] = cur.OwnerUserID, next.OwnerUserID
		}
		for k, v := range patch.Labels {
			if v == nil {
				delete(next.Labels, k)
			} else {
				next.Labels[k] = *v
			}
		}
		if fmt.Sprint(next.Labels) != fmt.Sprint(cur.Labels) {
			before["labels"], after["labels"] = cur.Labels, next.Labels
		}
		if len(after) == 0 { // nothing changed: no version bump, no audit
			res = cur
			return nil
		}
		if res, err = updateResource(r.Context(), m.q.WithTx(tx), m.q, next, m.now()); err != nil {
			return err
		}
		if err := m.audit(r, tx, "resource.update", id, map[string]any{"before": before, "after": after}, ""); err != nil {
			return err
		}
		return m.publish(r, tx, "inventory.resource.updated", res)
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	etag.Set(w, res.Version)
	httpx.JSON(w, http.StatusOK, res)
}

// ---- POST /resources/{id}:archive ----

func (m *InventoryModule) handleArchive(w http.ResponseWriter, r *http.Request) {
	if strings.TrimSpace(r.Header.Get("If-Match")) == "" {
		httpx.Fail(w, r, apierr.IfMatchRequired())
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "resource_id"))
	if err != nil {
		httpx.Fail(w, r, apierr.NotFound())
		return
	}
	var body struct {
		Reason string `json:"reason"`
		DryRun bool   `json:"dry_run"`
	}
	if err := httpx.Decode(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	body.Reason = strings.TrimSpace(body.Reason)
	if body.Reason == "" || utf8.RuneCountInString(body.Reason) > 500 {
		httpx.Fail(w, r, apierr.Validation(apierr.Field("/reason", "invalid_format", "Lý do phải từ 1-500 ký tự")))
		return
	}
	var res Resource
	err = m.tx.WithTx(r.Context(), func(tx pgx.Tx) error {
		cur, err := getResource(r.Context(), m.q.WithTx(tx), id, true)
		if err != nil {
			return err
		}
		if err := etag.CheckIfMatch(r, cur.Version); err != nil {
			return err
		}
		if cur.Status == "archived" {
			return apierr.New("inventory.already_archived")
		}
		now := m.now()
		cur.Status, cur.ArchivedAt, cur.ArchiveReason = "archived", &now, &body.Reason
		if body.DryRun { // preview only: nothing is written, nothing is audited
			res = cur
			return nil
		}
		if res, err = updateResource(r.Context(), m.q.WithTx(tx), m.q, cur, now); err != nil {
			return err
		}
		if err := m.audit(r, tx, "resource.archive", id, map[string]any{"status": "archived"}, body.Reason); err != nil {
			return err
		}
		return m.publish(r, tx, "inventory.resource.archived", res)
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if !body.DryRun {
		etag.Set(w, res.Version)
	}
	httpx.JSON(w, http.StatusOK, res)
}

func contains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}
