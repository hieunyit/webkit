// Package batch turns the per-object write of a module into a bulk endpoint "POST /<collection>:batch<Action>"
// (J1, docs/en/guides/bulk-actions.md). A module declares what to do to ONE object (Spec.Apply, normally the very
// service function its single-object endpoint calls) and which permission each object needs; the package does the
// rest, identically for every module:
//
//   - parses {"ids": [...], ...params} or, when Spec.Filter is set, {"filter": {<list query params>}, ...params}
//     ("select all N matching the filter": ids are resolved with the list query and its authorization); an action
//     that changes existing objects (Spec.Versions / Spec.Versioned) takes {"items": [{"id", "version"}], ...params}
//     instead, the If-Match of every object (spec 5.1, M3);
//   - caps the batch at Spec.Max (default MaxItems = 200): more ids, or a filter matching more, is 422
//     batch_too_large with the extensions count and max, so the client chunks by ids;
//   - runs every object in a savepoint of ONE transaction; checks Spec.Permission (plus Spec.MorePermissions) on
//     the scope of EACH object (Spec.Scope), exactly like the single-object route; with Spec.Reapplicable, objects
//     past the 48th share group savepoints so the transaction stays under PostgreSQL's 64 cached subtransactions;
//   - AllOrNothing (default): any failing object rolls everything back and answers 422 batch_failed with
//     errors[] {id, code, message}; PerItem: failing objects roll back to their savepoint, the others commit, and
//     the answer is 200 with a result per id;
//   - every audit entry written for the batch carries one batch_id (put in the context, so service functions that
//     call Audit.InTx themselves are covered, and set on the Change Apply returns);
//   - Idempotency-Key needs nothing here: the framework's idempotency middleware replays the stored response.
//
// Register it with Router.Batch:
//
//	r.Batch("/resources:batchDelete", batch.Handler(batch.Spec[batch.None]{
//		Deps:       func() module.Deps { return m.deps },
//		Permission: "resource:archive",
//		Scope:      m.scopesOf, // ids -> scope of each stored row; ids missing from the map are not_found
//		Apply: func(ctx context.Context, tx pgx.Tx, id uuid.UUID, _ *batch.None) (*module.Change, error) {
//			return m.deleteIn(ctx, tx, id) // the same function the single endpoint uses
//		},
//	}), module.Require("resource:archive"), module.AnyScope("customer"))
//
// Version check (spec 5.1 "changing an existing object MUST send If-Match"): an action with Spec.Versions (or
// Spec.Versioned) only takes items [{id, version}], version being the object's row version (its ETag "v<version>"
// from GET or the list). ids or filter, or an item without version, is 428 if_match_required for the whole request;
// a version that is no longer current fails that object with etag_mismatch (all_or_nothing: the batch rolls
// back, 422 batch_failed; per_item: only that object fails). Versions are compared on the rows locked by Spec.Lock.
package batch

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/platform/auditport"
	"github.com/hieunyit/webkit/go/internal/platform/besteffort"
	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/internal/platform/httpx"
	wklog "github.com/hieunyit/webkit/go/internal/platform/log"
	"github.com/hieunyit/webkit/go/module"
)

// MaxItems is the largest batch (ids per request, or ids a filter may match).
const MaxItems = 200

// Mode is what a failing object does to the request.
type Mode string

const (
	// AllOrNothing (default): one failing object rolls the whole batch back; 422 batch_failed lists the failures.
	AllOrNothing Mode = "all_or_nothing"
	// PerItem: failing objects are skipped (rolled back to their savepoint), the others commit; 200 with a result
	// per id. Opt in per action, for actions whose objects are independent (resend an invitation, retry a job).
	PerItem Mode = "per_item"
)

// CodeETagMismatch is the per-object code (errors[] / results[]) of an object whose version is no longer current:
// the same code as the 412 of the single-object endpoint's If-Match (DECISIONS O1: one stale-version code).
const CodeETagMismatch = "etag_mismatch"

// CodePreconditionFailed is the former name of CodeETagMismatch.
//
// Deprecated: use CodeETagMismatch; the API no longer answers precondition_failed (DECISIONS O1).
const CodePreconditionFailed = CodeETagMismatch

// staleMessage is the message of etag_mismatch (the client re-reads the rows and retries).
const staleMessage = "The object was modified; reload and retry"

// None is the parameter type of an action that takes no parameter besides ids/filter.
type None struct{}

// Result is the outcome of one id.
type Result struct {
	ID      uuid.UUID `json:"id"`
	Status  string    `json:"status"` // ok | error
	Code    string    `json:"code,omitempty"`
	Message string    `json:"message,omitempty"`
}

// Response is the 200 body of every batch endpoint (BatchResult in api/core.openapi.yaml).
type Response struct {
	BatchID   uuid.UUID `json:"batch_id"`
	Mode      Mode      `json:"mode"`
	Total     int       `json:"total"`
	Succeeded int       `json:"succeeded"`
	Failed    int       `json:"failed"`
	Results   []Result  `json:"results"`
}

// ItemError is one entry of errors[] of a 422 batch_failed.
type ItemError struct {
	ID      uuid.UUID `json:"id"`
	Code    string    `json:"code"`
	Message string    `json:"message"`
}

// FilterFunc resolves "all objects matching the list filter" to ids. q holds the filter as list query parameters;
// apply the list endpoint's query AND its authorization (scope filter). Return at most limit ids and the total
// number of matches (total > limit answers 422 batch_too_large with count = total).
type FilterFunc func(ctx context.Context, q url.Values, limit int) (ids []uuid.UUID, total int64, err error)

// Spec declares one bulk action. P is the struct of the shared parameters, decoded strictly from the body fields
// other than ids and filter (None for an action without parameters).
type Spec[P any] struct {
	// Deps returns the module's Deps (Tx or DB, Authz, Audit, Events); a func so it is read per request, after Init.
	Deps func() module.Deps
	// Mode: AllOrNothing ("" too) or PerItem.
	Mode Mode
	// Max caps the batch (0 = MaxItems; never above MaxItems).
	Max int
	// Permission is checked for every object on its scope (Scope), like the Require of the single-object route.
	// "" = no per-object check by the package: then Apply MUST call the single endpoint's own authorization.
	Permission string
	// MorePermissions adds permissions that depend on the parameters (e.g. resource:archive when the batch
	// archives), checked like Permission.
	MorePermissions func(p *P) []string
	// Scope maps ids to the permission scope of each stored object, in one query, inside the batch transaction.
	// An id missing from the map is not_found; a nil scope means system-wide. nil Scope: Permission is checked
	// system-wide and Apply reports unknown ids.
	Scope func(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) (map[uuid.UUID]*module.ScopeRef, error)
	// Validate checks the parameters once, before any object (422 validation_failed).
	Validate func(p *P) []apierr.FieldError
	// Filter enables {"filter": {...}}; nil = only ids are accepted.
	Filter FilterFunc
	// FilterKeys is the allow-list of filter parameters (the list endpoint's filters); any other key, or an empty
	// filter, is 422. Required with Filter: a misspelt key must never widen "all matching" to everything.
	FilterKeys []string
	// Lock locks the rows of ids (sorted, distinct) in id order before any object runs, e.g.
	// batch.LockRows("core.users"), so concurrent batches and single-object writes take row locks in one order.
	Lock func(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) error
	// Finish (optional) runs once in the batch transaction after every object, with the ids that succeeded, e.g. to
	// send one summary notification instead of one per object. An error aborts the request.
	Finish func(ctx context.Context, tx pgx.Tx, ok []uuid.UUID, p *P) error
	// Versions makes the action version-checked (spec 5.1): the body must be items [{id, version}] (ids, filter or
	// an item without version is 428 if_match_required). It returns the current version of each object, in one
	// query inside the batch transaction after Lock (normally RowVersions(table)); the package compares it with the
	// item's version after the permission check and before Apply, and fails a stale object with
	// etag_mismatch. An id missing from the map is not_found. Filter is not accepted with Versions.
	Versions func(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) (map[uuid.UUID]int64, error)
	// Versioned makes the action version-checked like Versions, for actions whose Apply runs the single endpoint's
	// own authorization (Permission ""): Apply MUST call CheckVersion with the object's current version after that
	// authorization (so a stale version never reveals an object the caller may not see). An object whose Apply
	// succeeds without calling CheckVersion aborts the request (500): a forgotten check is never silent.
	Versioned bool
	// TargetType names the objects of the batch in the authz.permission_denied entries of refused objects (AUD-02);
	// "" derives it from the route ("/role-bindings:batchDelete" -> "role_binding").
	TargetType string
	// Apply changes ONE object in tx (a savepoint) and returns its audit Change, or nil when it audited by itself.
	// An *apierr.Error (4xx) fails this object; any other error aborts the request (500). Apply runs once per object
	// unless Reapplicable is set.
	Apply func(ctx context.Context, tx pgx.Tx, id uuid.UUID, p *P) (*module.Change, error)
	// Reapplicable (opt-in, default false) keeps large batches under PostgreSQL's 64 cached subtransactions per
	// backend: past the 48th object, objects share at most 12 group savepoints instead of one savepoint each. When
	// an object of a group fails, the group rolls back and the objects that had succeeded in it are applied again, so
	// Apply may run several times for one object (once more per later failure in its group; never after a failure
	// in AllOrNothing, which rolls back anyway). Set it only when Apply:
	//   - changes state only through tx (deferring everything else with AfterCommit), and records no refusal
	//     outcome of its own for an object that then succeeds;
	//   - is deterministic for the rows Lock holds: run again on the same transaction state it gives the same result.
	// Results, hooks and audit entries are then those of one savepoint per object. Savepoints Apply opens itself
	// still count against the 64: an Apply that releases its own savepoints should not set it.
	Reapplicable bool
}

type afterKey struct{}

// AfterCommit registers fn to run once the batch transaction has committed (send the e-mail of an object). Call it
// at the end of Apply, when the object succeeded; hooks of objects or batches that roll back never run. Outside a
// batch it runs fn immediately.
func AfterCommit(ctx context.Context, fn func()) {
	if h, ok := ctx.Value(afterKey{}).(*[]func()); ok {
		*h = append(*h, fn)
		return
	}
	fn()
}

// ID is the batch id in ctx (set for Apply and everything it calls), if any.
func ID(ctx context.Context) (uuid.UUID, bool) {
	id, ok := ctx.Value(idKey{}).(uuid.UUID)
	return id, ok
}

type idKey struct{}

type versionKey struct{}

// itemVersion is the expected version of the object Apply is working on (Spec.Versioned).
type itemVersion struct {
	want    int64
	checked bool
}

// CheckVersion compares current, the version of the object Apply is changing (read on the locked row, after the
// action's authorization), with the version the client sent for it. A different version is 412 etag_mismatch,
// which fails that object with etag_mismatch. Outside a version-checked batch it returns nil.
func CheckVersion(ctx context.Context, current int64) error {
	iv, ok := ctx.Value(versionKey{}).(*itemVersion)
	if !ok {
		return nil
	}
	iv.checked = true
	if iv.want != current {
		return apierr.ETagMismatch()
	}
	return nil
}

func (s Spec[P]) versioned() bool { return s.Versions != nil || s.Versioned }

var errRollback = errors.New("batch: rolled back")

// Handler builds the http.HandlerFunc of the action; register it with Router.Batch.
func Handler[P any](s Spec[P]) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ids, versions, params, err := parse(r, s)
		if err != nil {
			httpx.Fail(w, r, err)
			return
		}
		run(w, r, s, ids, versions, params)
	}
}

func (s Spec[P]) max() int {
	if s.Max <= 0 || s.Max > MaxItems {
		return MaxItems
	}
	return s.Max
}

func (s Spec[P]) mode() Mode {
	if s.Mode == PerItem {
		return PerItem
	}
	return AllOrNothing
}

// TooLarge is the 422 batch_too_large answer: count objects requested or matched, max allowed.
func TooLarge(count int64, limit int) error {
	return apierr.New(apierr.CodeBatchTooLarge).
		WithDetail(fmt.Sprintf("The batch has %d items; the maximum is %d. Split it into smaller batches", count, limit)).
		With("count", count).With("max", limit)
}

func parse[P any](r *http.Request, s Spec[P]) ([]uuid.UUID, map[uuid.UUID]int64, *P, error) {
	raw, err := readObject(r)
	if err != nil {
		return nil, nil, nil, err
	}
	rawIDs, hasIDs := raw["ids"]
	rawFilter, hasFilter := raw["filter"]
	rawItems, hasItems := raw["items"]
	delete(raw, "ids")
	delete(raw, "filter")
	delete(raw, "items")
	targets := 0
	for _, has := range []bool{hasIDs, hasFilter, hasItems} {
		if has {
			targets++
		}
	}
	switch {
	case targets > 1:
		return nil, nil, nil, apierr.Validation(apierr.Field("", apierr.FieldInvalidFormat, "Send only one of ids, items or filter"))
	case s.versioned() && (hasIDs || hasFilter):
		// Spec 5.1: changing an existing object needs its version (If-Match); ids and filter carry none.
		return nil, nil, nil, apierr.IfMatchRequired().WithDetail("This action changes existing objects: send items [{id, version}] with the version (ETag) read from the list")
	case hasItems && !s.versioned():
		return nil, nil, nil, apierr.Validation(apierr.Field("/items", apierr.FieldUnknownField, "This action takes ids, not items"))
	case hasFilter && (s.Filter == nil || len(s.FilterKeys) == 0):
		return nil, nil, nil, apierr.Validation(apierr.Field("/filter", apierr.FieldUnknownField, "This action does not take a filter; send ids"))
	case targets == 0 && s.versioned():
		return nil, nil, nil, apierr.Validation(apierr.Field("/items", apierr.FieldRequired, "items is required"))
	case targets == 0:
		return nil, nil, nil, apierr.Validation(apierr.Field("/ids", apierr.FieldRequired, "ids is required"))
	}

	params := new(P)
	rest, _ := json.Marshal(raw)
	if err := strictUnmarshal(rest, params); err != nil {
		return nil, nil, nil, apierr.Validation(apierr.Field("", apierr.FieldInvalidFormat, "Invalid parameters")).WithCause(err)
	}
	if s.Validate != nil {
		if fe := s.Validate(params); len(fe) > 0 {
			return nil, nil, nil, apierr.Validation(fe...)
		}
	}

	limit := s.max()
	if hasFilter {
		q, err := filterValues(rawFilter, s.FilterKeys)
		if err != nil {
			return nil, nil, nil, err
		}
		ids, total, err := s.Filter(r.Context(), q, limit)
		if err != nil {
			return nil, nil, nil, err
		}
		if total > int64(limit) || int64(len(ids)) < total {
			return nil, nil, nil, TooLarge(total, limit)
		}
		return sortIDs(ids), nil, params, nil
	}
	if hasItems {
		ids, versions, err := parseItems(rawItems, limit)
		if err != nil {
			return nil, nil, nil, err
		}
		return ids, versions, params, nil
	}

	var strs []string
	if err := json.Unmarshal(rawIDs, &strs); err != nil {
		return nil, nil, nil, apierr.Validation(apierr.Field("/ids", apierr.FieldInvalidFormat, "ids must be an array of UUIDs"))
	}
	if len(strs) > limit {
		return nil, nil, nil, TooLarge(int64(len(strs)), limit)
	}
	if len(strs) == 0 {
		return nil, nil, nil, apierr.Validation(apierr.Field("/ids", apierr.FieldOutOfRange, "At least one id is required"))
	}
	ids := make([]uuid.UUID, 0, len(strs))
	seen := make(map[uuid.UUID]bool, len(strs))
	var fe []apierr.FieldError
	for i, str := range strs {
		p := "/ids/" + strconv.Itoa(i)
		id, err := uuid.Parse(str)
		switch {
		case err != nil:
			fe = append(fe, apierr.Field(p, apierr.FieldInvalidFormat, "id must be a UUID"))
		case seen[id]:
			fe = append(fe, apierr.Field(p, apierr.FieldDuplicate, "Duplicate id in the batch"))
		default:
			seen[id] = true
			ids = append(ids, id)
		}
	}
	if len(fe) > 0 {
		return nil, nil, nil, apierr.Validation(fe...)
	}
	return sortIDs(ids), nil, params, nil
}

// parseItems decodes items [{id, version}] (1..limit, distinct ids). An item without version is 428
// if_match_required for the whole request (the If-Match of that object is missing).
func parseItems(raw json.RawMessage, limit int) ([]uuid.UUID, map[uuid.UUID]int64, error) {
	var items []json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, nil, apierr.Validation(apierr.Field("/items", apierr.FieldInvalidFormat, "items must be an array of {id, version}"))
	}
	if len(items) > limit {
		return nil, nil, TooLarge(int64(len(items)), limit)
	}
	if len(items) == 0 {
		return nil, nil, apierr.Validation(apierr.Field("/items", apierr.FieldOutOfRange, "At least one item is required"))
	}
	ids := make([]uuid.UUID, 0, len(items))
	versions := make(map[uuid.UUID]int64, len(items))
	seen := make(map[uuid.UUID]bool, len(items))
	var fe []apierr.FieldError
	missing := false
	for i, rawItem := range items {
		p := "/items/" + strconv.Itoa(i)
		var it struct {
			ID      string `json:"id"`
			Version *int64 `json:"version"`
		}
		if err := strictUnmarshal(rawItem, &it); err != nil {
			fe = append(fe, apierr.Field(p, apierr.FieldInvalidFormat, "Item must be {id, version}"))
			continue
		}
		id, err := uuid.Parse(it.ID)
		switch {
		case err != nil:
			fe = append(fe, apierr.Field(p+"/id", apierr.FieldInvalidFormat, "id must be a UUID"))
		case seen[id]:
			fe = append(fe, apierr.Field(p+"/id", apierr.FieldDuplicate, "Duplicate id in the batch"))
		case it.Version == nil:
			seen[id] = true
			missing = true
		case *it.Version < 1:
			fe = append(fe, apierr.Field(p+"/version", apierr.FieldOutOfRange, "version must be an integer >= 1"))
		default:
			seen[id] = true
			ids = append(ids, id)
			versions[id] = *it.Version
		}
	}
	if len(fe) > 0 {
		return nil, nil, apierr.Validation(fe...)
	}
	if missing {
		return nil, nil, apierr.IfMatchRequired().WithDetail("Every item needs the version (ETag) of its object")
	}
	return sortIDs(ids), versions, nil
}

// filterValues turns {"status": "active", "label": ["a:b", "c"]} into list query parameters. Paging and shape
// parameters are not filters and are rejected.
func filterValues(raw json.RawMessage, keys []string) (url.Values, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil || m == nil {
		return nil, apierr.Validation(apierr.Field("/filter", apierr.FieldInvalidFormat, "filter must be an object"))
	}
	if len(m) == 0 {
		return nil, apierr.Validation(apierr.Field("/filter", apierr.FieldRequired, "filter is empty: send at least one filter parameter"))
	}
	if len(m) > 20 {
		return nil, apierr.Validation(apierr.Field("/filter", apierr.FieldOutOfRange, "filter takes at most 20 parameters"))
	}
	q := url.Values{}
	for k, v := range m {
		if !slices.Contains(keys, k) {
			return nil, apierr.Validation(apierr.Field("/filter", apierr.FieldUnknownField, "Unsupported filter parameter"))
		}
		var one string
		if json.Unmarshal(v, &one) == nil {
			q.Set(k, one)
			continue
		}
		var many []string
		if json.Unmarshal(v, &many) != nil || len(many) > 50 {
			return nil, apierr.Validation(apierr.Field("/filter/"+k, apierr.FieldInvalidFormat, "Filter value must be a string or an array of strings"))
		}
		q[k] = many
	}
	return q, nil
}

func run[P any](w http.ResponseWriter, r *http.Request, s Spec[P], ids []uuid.UUID, want map[uuid.UUID]int64, p *P) {
	ctx := r.Context()
	deps := s.Deps()
	mode := s.mode()
	batchID, err := uuid.NewV7()
	if err != nil {
		batchID = uuid.New()
	}
	var hooks []func()
	audits := &auditport.Deferred{} // appended at the end: the audit chain head is taken once, last
	bctx := context.WithValue(context.WithValue(auditport.WithBatchID(ctx, batchID), idKey{}, batchID), afterKey{}, &hooks)
	bctx = auditport.WithDeferred(bctx, audits)
	perms := []string{}
	if s.Permission != "" {
		perms = append(perms, s.Permission)
	}
	if s.MorePermissions != nil {
		perms = append(perms, s.MorePermissions(p)...)
	}

	results := make([]Result, len(ids))
	failed := 0
	var denials []denial // objects refused for lack of right (AUD-02), audited after the batch tx
	err = withTx(bctx, deps, func(tx pgx.Tx) error {
		if s.Lock != nil && len(ids) > 0 {
			if e := s.Lock(bctx, tx, ids); e != nil {
				return e
			}
		}
		var scopes map[uuid.UUID]*module.ScopeRef
		if s.Scope != nil && len(ids) > 0 {
			var e error
			if scopes, e = s.Scope(bctx, tx, ids); e != nil {
				return e
			}
		}
		var current map[uuid.UUID]int64 // versions of the locked rows (spec 5.1), compared per object below
		if s.Versions != nil && len(ids) > 0 {
			var e error
			if current, e = s.Versions(bctx, tx, ids); e != nil {
				return e
			}
		}
		verdicts := map[string]error{} // one Authz.Check per (perm, scope)
		// failAt records err as the result of object m; out (set around Apply) tells whether Apply already audited
		// its own refusal. An error that is not a per-object failure is returned: it aborts the request.
		failAt := func(m member, out *apierr.Outcome, err error) error {
			e, ok := apierr.As(err)
			if !ok || e.Status >= http.StatusInternalServerError {
				return err
			}
			if apierr.IsDenial(e) {
				if out == nil || !outAudited(out) {
					denials = append(denials, denial{id: m.id, scope: m.sc, err: e})
				}
			}
			code, msg := e.Code, e.Detail
			if len(e.Fields) > 0 {
				code, msg = e.Fields[0].Code, e.Fields[0].Message
			}
			if e.Code == apierr.CodeETagMismatch { // If-Match of this object failed (412 semantics)
				code, msg = CodeETagMismatch, staleMessage
			}
			if msg == "" {
				msg = e.Title
			}
			results[m.i] = Result{ID: m.id, Status: "error", Code: code, Message: msg}
			failed++
			return nil
		}
		// runApply applies object m in q (its savepoint or its group's) and records its Change. applyErr fails the
		// object; fatal aborts the request.
		runApply := func(q pgx.Tx, m member) (applyErr error, out *apierr.Outcome, fatal error) {
			ictx, o := apierr.WithOutcome(bctx)
			var iv *itemVersion
			if s.versioned() {
				iv = &itemVersion{want: want[m.id]}
				ictx = context.WithValue(ictx, versionKey{}, iv)
			}
			c, e := s.Apply(ictx, q, m.id, p)
			if e == nil && s.Versions == nil && iv != nil && !iv.checked {
				return nil, o, fmt.Errorf("batch: Spec.Versioned but Apply did not call batch.CheckVersion for %s", m.id)
			}
			if e == nil && c != nil {
				c.Audit.BatchID = batchID
				e = deps.Record(bctx, q, c)
			}
			return e, o, nil
		}
		// B7-L: a savepoint released after a write keeps its subtransaction id until the commit, and more than 64
		// overflow the backend's subxid cache: every snapshot in the cluster then reads pg_subtrans while this
		// transaction runs. With Spec.Reapplicable, the first savepointBudget objects get a savepoint each (released
		// counts them) and the rest share at most maxGroups group savepoints (applyGrouped); without it, every object
		// keeps its own savepoint.
		released, grouped, groupSize := 0, false, 1
		var grp pgx.Tx       // open group savepoint
		var members []member // objects applied in grp so far
		var gHooks, gAudits int
		applyOne := func(m member) error {
			sp, e := beginSavepoint(bctx, tx, "webkit_batch_item") // a failing object must not poison the transaction
			if e != nil {
				return e
			}
			mark, amark := len(hooks), audits.Len()
			e, out, fatal := runApply(sp, m)
			if fatal != nil {
				_ = sp.Rollback(bctx)
				return fatal
			}
			if e != nil {
				_ = sp.Rollback(bctx)
				hooks = hooks[:mark] // the object's after-commit work and audit entries are void
				audits.Truncate(amark)
				return failAt(m, out, e)
			}
			if e := sp.Commit(bctx); e != nil {
				return e
			}
			released++
			return nil
		}
		closeGroup := func() error {
			if grp == nil {
				return nil
			}
			e := grp.Commit(bctx)
			grp, members = nil, nil
			released++
			return e
		}
		// applyGrouped applies m in the open group savepoint. When an object fails, the group rolls back (with the
		// after-commit work and audit entries of its objects) and the objects that had succeeded in it are applied
		// again in a new group: their earlier run left nothing behind, so every object's result and effects are those
		// of one savepoint per object.
		applyGrouped := func(m member) error {
			for work := []member{m}; len(work) > 0; {
				cur := work[0]
				work = work[1:]
				if grp == nil {
					var e error
					if grp, e = beginSavepoint(bctx, tx, "webkit_batch_group"); e != nil {
						return e
					}
					gHooks, gAudits = len(hooks), audits.Len()
				}
				e, out, fatal := runApply(grp, cur)
				if fatal != nil {
					return fatal
				}
				if e == nil {
					if members = append(members, cur); len(members) >= groupSize {
						if e := closeGroup(); e != nil {
							return e
						}
					}
					continue
				}
				_ = grp.Rollback(bctx)
				hooks = hooks[:gHooks]
				audits.Truncate(gAudits)
				again := members
				grp, members = nil, nil
				if mode == AllOrNothing {
					again = nil // the batch rolls back anyway: their results stay ok and nothing is applied again
				}
				if fe := failAt(cur, out, e); fe != nil {
					return fe
				}
				work = append(again, work...)
			}
			return nil
		}
		for i, id := range ids {
			results[i] = Result{ID: id, Status: "ok"}
			var sc *module.ScopeRef
			fail := func(err error) error { return failAt(member{i: i, id: id, sc: sc}, nil, err) }
			if s.Scope != nil {
				var ok bool
				if sc, ok = scopes[id]; !ok {
					// Like the single endpoint (Scoped: unknown id -> system-wide check, then 404): a caller without
					// the permission system-wide gets permission_denied, so ids are no existence oracle.
					missing := apierr.NotFound()
					if e := checkPerms(bctx, deps, perms, nil, verdicts); e != nil {
						missing = apierr.From(e)
					}
					if e := fail(missing); e != nil {
						return e
					}
					continue
				}
			}
			if e := checkPerms(bctx, deps, perms, sc, verdicts); e != nil {
				if fe := fail(e); fe != nil {
					return fe
				}
				continue
			}
			if s.Versions != nil {
				cur, ok := current[id]
				switch {
				case !ok:
					e := fail(apierr.NotFound())
					if e != nil {
						return e
					}
					continue
				case cur != want[id]:
					if e := fail(apierr.ETagMismatch()); e != nil {
						return e
					}
					continue
				}
			}
			m := member{i: i, id: id, sc: sc}
			if s.Reapplicable && !grouped && released >= savepointBudget {
				grouped, groupSize = true, max(1, (len(ids)-i+maxGroups-1)/maxGroups)
			}
			apply := applyOne
			if grouped {
				apply = applyGrouped
			}
			if e := apply(m); e != nil {
				return e
			}
		}
		if e := closeGroup(); e != nil {
			return e
		}
		if failed > 0 && mode == AllOrNothing {
			return errRollback
		}
		if s.Finish != nil {
			ok := make([]uuid.UUID, 0, len(ids)-failed)
			for _, res := range results {
				if res.Status == "ok" {
					ok = append(ok, res.ID)
				}
			}
			if e := s.Finish(bctx, tx, ok, p); e != nil {
				return e
			}
		}
		return audits.Flush(tx)
	})
	module.RequestMemoFrom(ctx).Reset() // bindings or roles may have changed: drop memoized authz of this request
	auditDenials(r, s.Deps().Audit, s.Deps().Log, s.TargetType, perms, batchID, denials)
	switch {
	case errors.Is(err, errRollback):
		errs := make([]ItemError, 0, failed)
		for _, res := range results {
			if res.Status == "error" {
				errs = append(errs, ItemError{ID: res.ID, Code: res.Code, Message: res.Message})
			}
		}
		httpx.Fail(w, r, apierr.New(apierr.CodeBatchFailed).
			WithDetail(fmt.Sprintf("%d/%d items failed; nothing was applied", failed, len(ids))).
			With("errors", errs))
		return
	case err != nil:
		httpx.Fail(w, r, err)
		return
	}
	for _, fn := range hooks {
		fn()
	}
	httpx.JSON(w, http.StatusOK, Response{BatchID: batchID, Mode: mode, Total: len(ids), Succeeded: len(ids) - failed,
		Failed: failed, Results: results})
}

// savepointBudget and maxGroups bound the subtransactions a Reapplicable batch keeps (B7-L): savepointBudget objects with a
// savepoint each, then at most maxGroups group savepoints, under PostgreSQL's 64 cached subxids per backend.
const (
	savepointBudget = 48
	maxGroups       = 12
)

// savepoint is the savepoint of one object or group, as the pgx.Tx Apply works in: Commit releases it and Rollback
// rolls back to it and releases it. pgx's own nested Rollback leaves the savepoint open, and every write after it
// then assigns that open subtransaction an id as well, one more per failed object (B7-L).
type savepoint struct {
	pgx.Tx
	name   string
	closed bool
}

func beginSavepoint(ctx context.Context, tx pgx.Tx, name string) (*savepoint, error) {
	if _, err := tx.Exec(ctx, "SAVEPOINT "+name); err != nil {
		return nil, err
	}
	return &savepoint{Tx: tx, name: name}, nil
}

func (sp *savepoint) Commit(ctx context.Context) error {
	if sp.closed {
		return pgx.ErrTxClosed
	}
	sp.closed = true
	_, err := sp.Exec(ctx, "RELEASE SAVEPOINT "+sp.name)
	return err
}

func (sp *savepoint) Rollback(ctx context.Context) error {
	if sp.closed {
		return pgx.ErrTxClosed
	}
	sp.closed = true
	if _, err := sp.Exec(ctx, "ROLLBACK TO SAVEPOINT "+sp.name); err != nil {
		return err
	}
	_, err := sp.Exec(ctx, "RELEASE SAVEPOINT "+sp.name)
	return err
}

// member is one object of the batch that reached Apply: its index in ids, id and scope.
type member struct {
	i  int
	id uuid.UUID
	sc *module.ScopeRef
}

func outAudited(o *apierr.Outcome) bool { _, a := o.Written(); return a }

// denial is one object refused with permission_denied or self_action_forbidden.
type denial struct {
	id    uuid.UUID
	scope *module.ScopeRef
	err   *apierr.Error
}

// auditDenials records authz.permission_denied (result denied) for every object of the batch refused for lack of
// right (AUD-02, COMPLIANCE v5 gap #1): actor from ctx, the batch_id, the object as target, its scope, and changes
// {permission, route, code} like the router's own denial entry. It runs after the batch transaction ended, each
// entry in its own transaction (RecordOutcome), so the entries survive an all_or_nothing rollback. A batch answers
// 422 batch_failed or 200, never 403, so the router (serveAudited) never records these refusals a second time;
// objects whose Apply already recorded its refusal (RecordOutcome marks the per-object Outcome) are skipped.
//
// perms are the permissions the batch itself checked. When the entries are written with the core recorder of the
// request context (an in-process isolated plugin, B7-K), nothing the module chose goes into the core row as is: the
// target type comes from the route, and the problem's required_permission is kept only when it is one of perms.
func auditDenials(r *http.Request, a module.Audit, log *slog.Logger, targetType string, perms []string, batchID uuid.UUID,
	denials []denial) {
	if len(denials) == 0 {
		return
	}
	rec, ok := auditport.Outcome(a)
	sealed := !ok
	if !ok {
		// The Deps.Audit of an isolated plugin forwards InTx only: record with the core recorder the router put in
		// the request context (B7-K), like the router's own denial entries for that plugin's routes.
		rec, ok = auditport.OutcomeRecorderFrom(r.Context())
	}
	if !ok {
		// No recorder at all (a handler mounted outside the app router): not audited, but not silently.
		besteffort.Do(wklog.WithLogger(r.Context(), log), besteffort.OpDeniedAudit,
			errors.New("Deps.Audit cannot record outcomes"), "target_type", targetType)
		return
	}
	route := r.URL.Path
	if rc := chi.RouteContext(r.Context()); rc != nil && rc.RoutePattern() != "" {
		route = rc.RoutePattern()
	}
	if targetType == "" || sealed {
		targetType = targetTypeOf(route)
	}
	// Not the batch ctx: that one defers audit writes into the (finished) batch transaction.
	ctx, cancel := context.WithTimeout(auditport.WithBatchID(context.WithoutCancel(r.Context()), batchID), 10*time.Second)
	defer cancel()
	for _, d := range denials {
		entry := module.AuditEntry{
			Action:     "authz.permission_denied",
			TargetType: targetType,
			TargetID:   d.id,
			Scope:      d.scope,
			BatchID:    batchID,
			Changes:    map[string]any{"route": r.Method + " " + route, "code": d.err.Code},
		}
		if p, ok := d.err.Extra["required_permission"].(string); ok && p != "" && (!sealed || slices.Contains(perms, p)) {
			entry.Changes["permission"] = p
		}
		// Never masks the response.
		besteffort.Do(wklog.WithLogger(ctx, log), besteffort.OpDeniedAudit,
			rec.RecordOutcome(ctx, "denied", entry), "target_type", targetType)
	}
}

// targetTypeOf derives the object type from a batch route: the last path segment before ":batch", singular, with
// "-" as "_" ("/api/v1/role-bindings:batchDelete" -> "role_binding").
func targetTypeOf(route string) string {
	seg := route[strings.LastIndexByte(route, '/')+1:]
	if i := strings.IndexByte(seg, ':'); i >= 0 {
		seg = seg[:i]
	}
	return strings.ReplaceAll(strings.TrimSuffix(seg, "s"), "-", "_")
}

// checkPerms checks every perm on sc (nil = system-wide), memoizing verdicts per (perm, scope).
func checkPerms(ctx context.Context, deps module.Deps, perms []string, sc *module.ScopeRef, verdicts map[string]error) error {
	for _, perm := range perms {
		key := perm + "|"
		if sc != nil {
			key += sc.Module + "." + sc.Kind + ":" + sc.ID.String()
		}
		v, ok := verdicts[key]
		if !ok {
			if deps.Authz == nil {
				v = module.ErrPermissionDenied
			} else {
				v = deps.Authz.Check(ctx, perm, sc)
			}
			verdicts[key] = v
		}
		if v != nil {
			if errors.Is(v, module.ErrPermissionDenied) {
				return apierr.PermissionDenied(perm)
			}
			return v
		}
	}
	return nil
}

func withTx(ctx context.Context, d module.Deps, fn func(pgx.Tx) error) error {
	switch {
	case d.Tx != nil:
		return d.Tx.WithTx(ctx, fn)
	case d.DB != nil:
		return pgx.BeginFunc(ctx, d.DB, fn)
	}
	return errors.New("batch: Deps needs Tx or DB")
}

// readObject decodes the body through the shared strict decoder (415 unless application/json, 413, max depth, 400 on
// bad JSON), without the per-array cap: the id count is checked against the action's max (422 batch_too_large).
func readObject(r *http.Request) (map[string]json.RawMessage, error) {
	var raw map[string]json.RawMessage
	if err := httpx.DecodeBatch(r, &raw); err != nil {
		return nil, err
	}
	if raw == nil {
		return nil, apierr.InvalidRequest("The body must be a JSON object")
	}
	return raw, nil
}

func strictUnmarshal(b []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	return d.Decode(v)
}

func sortIDs(ids []uuid.UUID) []uuid.UUID {
	slices.SortFunc(ids, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
	return ids
}

// LockRows is a Spec.Lock for a table keyed by a uuid column "id": SELECT ... FOR UPDATE in id order. table is a
// constant of the module (never user input).
func LockRows(table string) func(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) error {
	sql := "SELECT id FROM " + table + " WHERE id = ANY($1) ORDER BY id FOR UPDATE"
	return func(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) error {
		_, err := tx.Exec(ctx, sql, ids)
		return err
	}
}

// RowVersions is a Spec.Versions for a table keyed by a uuid column "id" with a bigint column "version" (the
// source of the single endpoint's ETag): the current version of each row, read in the batch transaction after
// Spec.Lock has locked the rows. table is a constant of the module (never user input).
func RowVersions(table string) func(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) (map[uuid.UUID]int64, error) {
	sql := "SELECT id, version FROM " + table + " WHERE id = ANY($1)"
	return func(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) (map[uuid.UUID]int64, error) {
		rows, err := tx.Query(ctx, sql, ids)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		out := make(map[uuid.UUID]int64, len(ids))
		for rows.Next() {
			var id uuid.UUID
			var v int64
			if err := rows.Scan(&id, &v); err != nil {
				return nil, err
			}
			out[id] = v
		}
		return out, rows.Err()
	}
}
