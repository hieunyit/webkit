package backend

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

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
	"github.com/hieunyit/webkit/go/platform/validate"
)

// Item is one DX fixture record (schema DxfixItem of api/dxfix.openapi.yaml). The db tags name the columns: the list
// reads its sort keys from them (pagination.ListSource.Key).
type Item struct {
	ID         uuid.UUID                  `json:"id" db:"id"`
	Name       string                     `json:"name" db:"name"`
	Status     string                     `json:"status" db:"status"`
	Attributes map[string]json.RawMessage `json:"attributes" db:"attributes"`
	Version    int64                      `json:"version" db:"version"`
	CreatedAt  time.Time                  `json:"created_at" db:"created_at"`
	UpdatedAt  time.Time                  `json:"updated_at" db:"updated_at"`
	OwnerID    *uuid.UUID                 `json:"owner_id" db:"owner_id"`
	OwnerName  *string                    `json:"owner_name" db:"-"` // withOwnerNames (directory.go)
}

const (
	selectItem = `SELECT t.id, t.name, t.status, t.attributes, t.version, t.created_at, t.updated_at, t.owner_id FROM dxfix.dxfix t`
	returning  = `RETURNING id, name, status, attributes, version, created_at, updated_at, owner_id`
)

// listSchema is the allowlist of filters and sort keys of GET /dxfix (platform/query): status, created_at
// ranges, q on the name.
var listSchema = query.Schema{
	Fields: map[string]query.FieldSpec{
		"status":     {Column: "t.status", Kind: query.KindString, Enum: []string{"active", "archived"}},
		"created_at": {Column: "t.created_at", Kind: query.KindTime, TimeCol: true},
		"updated_at": {Column: "t.updated_at", Kind: query.KindTime, TimeCol: true},
	},
	SearchColumns: []string{"t.name"},
	SortFields:    map[string]string{"name": "t.name", "created_at": "t.created_at", "updated_at": "t.updated_at", "id": "t.id"},
	DefaultSort:   []query.SortTerm{{Field: "created_at", Column: "t.created_at", Desc: true}},
	IDColumn:      "t.id",
}

type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// one runs a statement that returns exactly one record; no row is 404.
func one(ctx context.Context, q querier, sql string, args ...any) (Item, error) {
	rows, _ := q.Query(ctx, sql, args...) // the error is reported by CollectExactlyOneRow
	it, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByName[Item])
	return it, db.NotFound(err)
}

func itemID(r *http.Request) (uuid.UUID, error) {
	id, err := uuid.Parse(chi.URLParam(r, "item_id"))
	if err != nil {
		return uuid.Nil, apierr.NotFound()
	}
	return id, nil
}

// handleList: GET /dxfix (page_size, page_token, include_total, order_by, q, filters).
func (m *Module) handleList(w http.ResponseWriter, r *http.Request) {
	pagination.ServeList(w, r, m.deps.Pages, listSchema, pagination.ListSource[Item]{
		Fetch: func(ctx context.Context, where string, args []any, orderBy string, limit int) ([]Item, error) {
			// where and orderBy are built by platform/query from the allowlist above, never from raw input.
			rows, _ := m.deps.DB.Query(ctx, fmt.Sprintf("%s WHERE %s ORDER BY %s LIMIT %d", selectItem, where, orderBy, limit), args...)
			items, err := pgx.CollectRows(rows, pgx.RowToStructByName[Item])
			if err != nil {
				return nil, err
			}
			return items, withOwnerNames(ctx, m.deps.Directory, items) // one batched read for the page, never per row
		},
		Count: func(ctx context.Context, where string, args []any) (n int64, err error) {
			err = m.deps.DB.QueryRow(ctx, "SELECT count(*) FROM dxfix.dxfix t WHERE "+where, args...).Scan(&n)
			return n, err
		},
	})
}

// handleGet: GET /dxfix/{item_id}, with ETag and If-None-Match.
func (m *Module) handleGet(w http.ResponseWriter, r *http.Request) {
	id, err := itemID(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	it, err := one(r.Context(), m.deps.DB, selectItem+" WHERE t.id = $1", id)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if etag.CheckIfNoneMatch(w, r, it.Version) {
		return
	}
	if it, err = m.withOwnerName(r.Context(), it); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, it)
}

type createBody struct {
	Name       string                     `json:"name" validate:"trim,runes=1..120" code:"invalid_format" msg:"Name must be 1-120 characters"`
	Status     string                     `json:"status" validate:"oneof=active|archived" msg:"Status must be active or archived"`
	Attributes map[string]json.RawMessage `json:"attributes"`
}

// handleCreate: POST /dxfix (201 with Location and ETag; Idempotency-Key is handled by the core middleware).
func (m *Module) handleCreate(w http.ResponseWriter, r *http.Request) {
	var body createBody
	if err := httpx.Decode(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if body.Status == "" {
		body.Status = "active"
	}
	if body.Attributes == nil {
		body.Attributes = map[string]json.RawMessage{}
	}
	errs := append(validate.Fields(&body), attributeErrors(body.Attributes)...)
	if len(errs) > 0 {
		httpx.Fail(w, r, apierr.Validation(errs...))
		return
	}
	it, err := module.Write(r.Context(), m.deps, func(tx pgx.Tx) (Item, *module.Change, error) {
		it, err := one(r.Context(), tx, `INSERT INTO dxfix.dxfix (id, name, status, attributes, owner_id) VALUES ($1, $2, $3, $4, $5) `+returning,
			db.NewID(), strings.TrimSpace(body.Name), body.Status, body.Attributes, ownerOf(r.Context()))
		return it, &module.Change{Audit: module.AuditEntry{Action: "dxfix.create", TargetType: "dxfix", TargetID: it.ID,
			Changes: map[string]any{"name": it.Name, "status": it.Status, "attributes": it.Attributes}}}, err
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if it, err = m.withOwnerName(r.Context(), it); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	etag.Set(w, it.Version)
	w.Header().Set("Location", "/api/v1/dxfix/"+it.ID.String())
	httpx.JSON(w, http.StatusCreated, it)
}

type patchBody struct {
	Name       *string                    `json:"name" validate:"trim,runes=1..120" code:"invalid_format" msg:"Name must be 1-120 characters"`
	Status     *string                    `json:"status" validate:"oneof=active|archived" msg:"Status must be active or archived"`
	Attributes map[string]json.RawMessage `json:"attributes"` // null removes an optional field
}

// handlePatch: PATCH /dxfix/{item_id} (JSON Merge Patch; If-Match required, 428 and 415 come from the router).
func (m *Module) handlePatch(w http.ResponseWriter, r *http.Request) {
	id, err := itemID(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	var patch patchBody
	if err := validate.DecodeMergePatch(r, &patch); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	it, err := module.Write(r.Context(), m.deps, func(tx pgx.Tx) (Item, *module.Change, error) {
		old, err := one(r.Context(), tx, selectItem+" WHERE t.id = $1 FOR UPDATE", id)
		if err != nil {
			return Item{}, nil, err
		}
		if err := etag.CheckIfMatch(r, old.Version); err != nil {
			return Item{}, nil, err
		}
		next, diff := old, map[string]any{}
		if patch.Name != nil && strings.TrimSpace(*patch.Name) != old.Name {
			next.Name = strings.TrimSpace(*patch.Name)
			diff["name"] = next.Name
		}
		if patch.Status != nil && *patch.Status != old.Status {
			next.Status = *patch.Status
			diff["status"] = next.Status
		}
		if patch.Attributes != nil {
			next.Attributes = map[string]json.RawMessage{}
			for k, v := range old.Attributes {
				next.Attributes[k] = v
			}
			for k, v := range patch.Attributes {
				if string(v) == "null" {
					delete(next.Attributes, k)
				} else {
					next.Attributes[k] = v
				}
			}
			if errs := attributeErrors(next.Attributes); len(errs) > 0 {
				return Item{}, nil, apierr.Validation(errs...)
			}
			if !sameJSON(old.Attributes, next.Attributes) {
				diff["attributes"] = next.Attributes
			}
		}
		if len(diff) == 0 {
			return old, nil, nil
		}
		next, err = one(r.Context(), tx, `UPDATE dxfix.dxfix SET name = $2, status = $3, attributes = $4, version = version + 1, updated_at = now()
			WHERE id = $1 `+returning, id, next.Name, next.Status, next.Attributes)
		return next, &module.Change{Audit: module.AuditEntry{Action: "dxfix.update", TargetType: "dxfix", TargetID: id, Changes: diff}}, err
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if it, err = m.withOwnerName(r.Context(), it); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	etag.Set(w, it.Version)
	httpx.JSON(w, http.StatusOK, it)
}

// handleDelete: DELETE /dxfix/{item_id} (If-Match required).
func (m *Module) handleDelete(w http.ResponseWriter, r *http.Request) {
	id, err := itemID(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	_, err = module.Write(r.Context(), m.deps, func(tx pgx.Tx) (struct{}, *module.Change, error) {
		old, err := one(r.Context(), tx, selectItem+" WHERE t.id = $1 FOR UPDATE", id)
		if err != nil {
			return struct{}{}, nil, err
		}
		if err := etag.CheckIfMatch(r, old.Version); err != nil {
			return struct{}{}, nil, err
		}
		_, err = tx.Exec(r.Context(), `DELETE FROM dxfix.dxfix WHERE id = $1`, id)
		return struct{}{}, &module.Change{Audit: module.AuditEntry{Action: "dxfix.delete", TargetType: "dxfix", TargetID: id,
			Changes: map[string]any{"name": old.Name}}}, err
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// sameJSON compares two attribute objects by value (key order and spacing do not matter).
func sameJSON(a, b map[string]json.RawMessage) bool {
	canon := func(m map[string]json.RawMessage) []byte {
		v := map[string]any{}
		for k, raw := range m {
			var x any
			_ = json.Unmarshal(raw, &x) // decode-ignored: values were validated
			v[k] = x
		}
		out, _ := json.Marshal(v) // map keys are sorted
		return out
	}
	return bytes.Equal(canon(a), canon(b))
}
