// Package batch turns the per-object write of a module into a bulk endpoint "POST /<collection>:batch<Action>"
// (J1, docs/guides/bulk-actions.md). A module declares what to do to ONE object (Spec.Apply, normally the very
// service function its single-object endpoint calls) and which permission each object needs; the package does the
// rest, identically for every module:
//
//   - parses {"ids": [...], ...params} or, when Spec.Filter is set, {"filter": {<list query params>}, ...params}
//     ("select all N matching the filter": ids are resolved with the list query and its authorization);
//   - caps the batch at Spec.Max (default MaxItems = 200): more ids, or a filter matching more, is 422
//     batch_too_large with the extensions count and max, so the client chunks by ids;
//   - runs every object in a savepoint of ONE transaction; checks Spec.Permission (plus Spec.MorePermissions) on
//     the scope of EACH object (Spec.Scope), exactly like the single-object route;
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
// Objects in a batch are not version-checked (no If-Match): the request names many objects at once.
package batch

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/core/audit"
	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/internal/platform/httpx"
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
	// Apply changes ONE object in tx (a savepoint) and returns its audit Change, or nil when it audited by itself.
	// An *apierr.Error (4xx) fails this object; any other error aborts the request (500).
	Apply func(ctx context.Context, tx pgx.Tx, id uuid.UUID, p *P) (*module.Change, error)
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

var errRollback = errors.New("batch: rolled back")

// Handler builds the http.HandlerFunc of the action; register it with Router.Batch.
func Handler[P any](s Spec[P]) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ids, params, err := parse(r, s)
		if err != nil {
			httpx.Fail(w, r, err)
			return
		}
		run(w, r, s, ids, params)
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
		WithDetail(fmt.Sprintf("Lô có %d mục, tối đa %d; chia nhỏ theo ids", count, limit)).
		With("count", count).With("max", limit)
}

func parse[P any](r *http.Request, s Spec[P]) ([]uuid.UUID, *P, error) {
	raw, err := readObject(r)
	if err != nil {
		return nil, nil, err
	}
	rawIDs, hasIDs := raw["ids"]
	rawFilter, hasFilter := raw["filter"]
	delete(raw, "ids")
	delete(raw, "filter")
	switch {
	case hasIDs && hasFilter:
		return nil, nil, apierr.Validation(apierr.Field("/filter", apierr.FieldInvalidFormat, "Chỉ gửi một trong ids hoặc filter"))
	case hasFilter && (s.Filter == nil || len(s.FilterKeys) == 0):
		return nil, nil, apierr.Validation(apierr.Field("/filter", apierr.FieldUnknownField, "Thao tác này không nhận filter, hãy gửi ids"))
	case !hasIDs && !hasFilter:
		return nil, nil, apierr.Validation(apierr.Field("/ids", apierr.FieldRequired, "Thiếu ids"))
	}

	params := new(P)
	rest, _ := json.Marshal(raw)
	if err := strictUnmarshal(rest, params); err != nil {
		return nil, nil, apierr.Validation(apierr.Field("/", apierr.FieldInvalidFormat, "Tham số không hợp lệ: "+err.Error()))
	}
	if s.Validate != nil {
		if fe := s.Validate(params); len(fe) > 0 {
			return nil, nil, apierr.Validation(fe...)
		}
	}

	limit := s.max()
	if hasFilter {
		q, err := filterValues(rawFilter, s.FilterKeys)
		if err != nil {
			return nil, nil, err
		}
		ids, total, err := s.Filter(r.Context(), q, limit)
		if err != nil {
			return nil, nil, err
		}
		if total > int64(limit) || int64(len(ids)) < total {
			return nil, nil, TooLarge(total, limit)
		}
		return sortIDs(ids), params, nil
	}

	var strs []string
	if err := json.Unmarshal(rawIDs, &strs); err != nil {
		return nil, nil, apierr.Validation(apierr.Field("/ids", apierr.FieldInvalidFormat, "ids phải là mảng UUID"))
	}
	if len(strs) > limit {
		return nil, nil, TooLarge(int64(len(strs)), limit)
	}
	if len(strs) == 0 {
		return nil, nil, apierr.Validation(apierr.Field("/ids", apierr.FieldOutOfRange, "Cần ít nhất một id"))
	}
	ids := make([]uuid.UUID, 0, len(strs))
	seen := make(map[uuid.UUID]bool, len(strs))
	var fe []apierr.FieldError
	for i, str := range strs {
		p := "/ids/" + strconv.Itoa(i)
		id, err := uuid.Parse(str)
		switch {
		case err != nil:
			fe = append(fe, apierr.Field(p, apierr.FieldInvalidFormat, "id phải là UUID"))
		case seen[id]:
			fe = append(fe, apierr.Field(p, apierr.FieldDuplicate, "id bị trùng trong lô"))
		default:
			seen[id] = true
			ids = append(ids, id)
		}
	}
	if len(fe) > 0 {
		return nil, nil, apierr.Validation(fe...)
	}
	return sortIDs(ids), params, nil
}

// filterValues turns {"status": "active", "label": ["a:b", "c"]} into list query parameters. Paging and shape
// parameters are not filters and are rejected.
func filterValues(raw json.RawMessage, keys []string) (url.Values, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil || m == nil {
		return nil, apierr.Validation(apierr.Field("/filter", apierr.FieldInvalidFormat, "filter phải là object"))
	}
	if len(m) == 0 {
		return nil, apierr.Validation(apierr.Field("/filter", apierr.FieldRequired, "filter rỗng: gửi ít nhất một tham số lọc"))
	}
	if len(m) > 20 {
		return nil, apierr.Validation(apierr.Field("/filter", apierr.FieldOutOfRange, "filter tối đa 20 tham số"))
	}
	q := url.Values{}
	for k, v := range m {
		if !slices.Contains(keys, k) {
			return nil, apierr.Validation(apierr.Field("/filter", apierr.FieldUnknownField, "Tham số lọc không được hỗ trợ"))
		}
		var one string
		if json.Unmarshal(v, &one) == nil {
			q.Set(k, one)
			continue
		}
		var many []string
		if json.Unmarshal(v, &many) != nil || len(many) > 50 {
			return nil, apierr.Validation(apierr.Field("/filter/"+k, apierr.FieldInvalidFormat, "Giá trị lọc là chuỗi hoặc mảng chuỗi"))
		}
		q[k] = many
	}
	return q, nil
}

func run[P any](w http.ResponseWriter, r *http.Request, s Spec[P], ids []uuid.UUID, p *P) {
	ctx := r.Context()
	deps := s.Deps()
	mode := s.mode()
	batchID, err := uuid.NewV7()
	if err != nil {
		batchID = uuid.New()
	}
	var hooks []func()
	audits := &audit.Deferred{} // appended at the end: the audit chain head is taken once, last
	bctx := context.WithValue(context.WithValue(audit.WithBatchID(ctx, batchID), idKey{}, batchID), afterKey{}, &hooks)
	bctx = audit.WithDeferred(bctx, audits)
	perms := []string{}
	if s.Permission != "" {
		perms = append(perms, s.Permission)
	}
	if s.MorePermissions != nil {
		perms = append(perms, s.MorePermissions(p)...)
	}

	results := make([]Result, len(ids))
	failed := 0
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
		verdicts := map[string]error{} // one Authz.Check per (perm, scope)
		for i, id := range ids {
			results[i] = Result{ID: id, Status: "ok"}
			fail := func(err error) error {
				e, ok := apierr.As(err)
				if !ok || e.Status >= http.StatusInternalServerError {
					return err // not a per-object failure: abort the request
				}
				code, msg := e.Code, e.Detail
				if len(e.Fields) > 0 {
					code, msg = e.Fields[0].Code, e.Fields[0].Message
				}
				if msg == "" {
					msg = e.Title
				}
				results[i] = Result{ID: id, Status: "error", Code: code, Message: msg}
				failed++
				return nil
			}
			var sc *module.ScopeRef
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
			sp, e := tx.Begin(bctx) // savepoint: a failing object must not poison the transaction
			if e != nil {
				return e
			}
			mark, amark := len(hooks), audits.Len()
			c, e := s.Apply(bctx, sp, id, p)
			if e == nil && c != nil {
				c.Audit.BatchID = batchID
				e = deps.Record(bctx, sp, c)
			}
			if e != nil {
				_ = sp.Rollback(bctx)
				hooks = hooks[:mark] // the object's after-commit work and audit entries are void
				audits.Truncate(amark)
				if fe := fail(e); fe != nil {
					return fe
				}
				continue
			}
			if e := sp.Commit(bctx); e != nil {
				return e
			}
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
	switch {
	case errors.Is(err, errRollback):
		errs := make([]ItemError, 0, failed)
		for _, res := range results {
			if res.Status == "error" {
				errs = append(errs, ItemError{ID: res.ID, Code: res.Code, Message: res.Message})
			}
		}
		httpx.Fail(w, r, apierr.New(apierr.CodeBatchFailed).
			WithDetail(fmt.Sprintf("%d/%d mục lỗi, không mục nào được áp dụng", failed, len(ids))).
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

func readObject(r *http.Request) (map[string]json.RawMessage, error) {
	body, err := io.ReadAll(io.LimitReader(r.Body, httpx.MaxBody+1))
	if err != nil {
		return nil, apierr.InvalidRequest("Không đọc được nội dung yêu cầu")
	}
	if len(body) > httpx.MaxBody {
		return nil, apierr.PayloadTooLarge()
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(bytes.TrimSpace(body), &raw); err != nil || raw == nil {
		return nil, apierr.InvalidRequest("Body phải là một JSON object")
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
