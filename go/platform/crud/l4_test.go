package crud

import (
	"context"
	"errors"
	"maps"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/etag"
)

type base struct {
	ID      uuid.UUID `json:"id"`
	Version int64     `json:"-"`
}

type item struct {
	base
	Name   string            `json:"name"`
	Owner  *uuid.UUID        `json:"owner,omitempty"`
	Labels map[string]string `json:"labels"`
	Secret string            `json:"-"`
}

// L4: Diff by JSON name (embedded flattened, json:"-" never audited), limited by fields, nil when equal.
func TestL4_Diff(t *testing.T) {
	a := item{base: base{ID: uuid.New(), Version: 1}, Name: "a", Labels: map[string]string{"x": "1"}, Secret: "s1"}
	if Diff(a, a) != nil {
		t.Fatal("equal rows must have no diff")
	}
	b := a
	b.Name, b.Secret, b.Version, b.Labels = "b", "s2", 2, map[string]string{"x": "2"}
	d := Diff(a, b)
	before, after := d["before"].(map[string]any), d["after"].(map[string]any)
	if len(after) != 2 || after["name"] != "b" || before["name"] != "a" || after["labels"].(map[string]string)["x"] != "2" {
		t.Fatalf("diff %v", d)
	}
	if _, ok := after["Secret"]; ok {
		t.Fatal("json:\"-\" field leaked into the audit diff")
	}
	if d := Diff(a, b, "labels"); len(d["after"].(map[string]any)) != 1 {
		t.Fatalf("fields filter: %v", d)
	}
	if Diff(&a, &a) != nil {
		t.Fatal("pointer form")
	}
}

// L4: Apply copies present patch fields, merges map patches into a copy (null deletes), leaves absent fields alone
// and refuses a patch field the row does not have.
func TestL4_ApplyMergePatch(t *testing.T) {
	owner := uuid.New()
	cur := item{Name: "a", Labels: map[string]string{"keep": "1", "drop": "2"}}
	orig := maps.Clone(cur.Labels)
	next := cur
	v := "3"
	patch := struct {
		Name   *string            `json:"name"`
		Owner  *uuid.UUID         `json:"owner"`
		Labels map[string]*string `json:"labels"`
	}{Owner: &owner, Labels: map[string]*string{"drop": nil, "new": &v}}
	if err := Apply(&next, &patch); err != nil {
		t.Fatal(err)
	}
	if next.Name != "a" || next.Owner == nil || *next.Owner != owner || next.Owner == &owner {
		t.Fatalf("scalar fields: %+v", next)
	}
	if !maps.Equal(next.Labels, map[string]string{"keep": "1", "new": "3"}) || !maps.Equal(cur.Labels, orig) {
		t.Fatalf("labels %v (original %v must be untouched)", next.Labels, cur.Labels)
	}
	if d := Diff(cur, next); len(d["after"].(map[string]any)) != 2 {
		t.Fatalf("diff after apply: %v", d)
	}
	bad := struct {
		Nope *string `json:"nope"`
	}{Nope: &v}
	if err := Apply(&next, bad); err == nil {
		t.Fatal("unknown patch field must be an error")
	}
	wrong := struct {
		Name *int `json:"name"`
	}{Name: new(int)}
	if err := Apply(&next, wrong); err == nil {
		t.Fatal("type mismatch must be an error")
	}
}

type memRows struct {
	row    item
	stores int
}

func (m *memRows) rows() Rows[item] {
	return Rows[item]{
		Lock: func(_ context.Context, _ pgx.Tx, id uuid.UUID) (item, error) {
			if id != m.row.ID {
				return item{}, apierr.NotFound()
			}
			return m.row, nil
		},
		Store: func(_ context.Context, _ pgx.Tx, next item) (item, error) {
			if next.Version != m.row.Version {
				return item{}, apierr.ETagMismatch()
			}
			m.stores++
			next.Version++
			m.row = next
			return next, nil
		},
		Version: func(i item) int64 { return i.Version },
	}
}

// L4: Rows.Update checks If-Match (428/412/404) before editing, stores only a real change, and Preview never stores.
func TestL4_RowsLockedUpdate(t *testing.T) {
	m := &memRows{row: item{base: base{ID: uuid.New(), Version: 3}, Name: "a", Labels: map[string]string{}}}
	rename := func(n string) func(*item) error { return func(i *item) error { i.Name = n; return nil } }
	do := func(ifMatch string, id uuid.UUID, edit func(*item) error) (item, map[string]any, error) {
		r := httptest.NewRequest("PATCH", "/", strings.NewReader(""))
		if ifMatch != "" {
			r.Header.Set("If-Match", ifMatch)
		}
		return m.rows().Update(r, nil, id, edit)
	}
	for _, c := range []struct {
		ifMatch string
		id      uuid.UUID
		code    string
	}{{"", m.row.ID, apierr.CodeIfMatchRequired}, {etag.Format(2), m.row.ID, apierr.CodeETagMismatch}, {etag.Format(3), uuid.New(), apierr.CodeNotFound}} {
		if _, _, err := do(c.ifMatch, c.id, rename("x")); !apierr.HasCode(err, c.code) {
			t.Errorf("if-match %q: %v want %s", c.ifMatch, err, c.code)
		}
	}
	if res, diff, err := do(etag.Format(3), m.row.ID, rename("a")); err != nil || diff != nil || m.stores != 0 || res.Version != 3 {
		t.Fatalf("no-op: %v %v stores=%d", err, diff, m.stores)
	}
	res, diff, err := do(`W/"x", `+etag.Format(3), m.row.ID, rename("b"))
	if err != nil || diff == nil || m.stores != 1 || res.Version != 4 || res.Name != "b" {
		t.Fatalf("update: %v %v %+v", err, diff, res)
	}
	boom := errors.New("refused")
	if _, _, err := do(etag.Format(4), m.row.ID, func(*item) error { return boom }); !errors.Is(err, boom) || m.stores != 1 {
		t.Fatalf("edit error: %v", err)
	}
	r := httptest.NewRequest("POST", "/", nil)
	r.Header.Set("If-Match", etag.Format(4))
	if p, err := m.rows().Preview(r, nil, m.row.ID, rename("preview")); err != nil || p.Name != "preview" || m.row.Name != "b" || m.stores != 1 {
		t.Fatalf("preview: %v %+v", err, p)
	}
	// Apply (no request): a stale cur loses the race at Store.
	if _, _, err := m.rows().Apply(context.Background(), nil, item{base: base{ID: m.row.ID, Version: 1}}, rename("z")); !apierr.HasCode(err, apierr.CodeETagMismatch) {
		t.Fatalf("stale Apply: %v", err)
	}
}

// L4: ImportKind decides create / update / unchanged / error per mode and re-plans inside the commit.
func TestL4_ImportKindByKey(t *testing.T) {
	db := map[string]item{"old": {Name: "old", Labels: map[string]string{"o": "a"}}}
	var inserted, updated []string
	var lastDiff map[string]any
	k := ImportKind(ImportSpec[item]{
		Code: "items", Permission: "item:write", KeyColumn: "name",
		Parse: func(_ context.Context, _ module.ImportRequest, row map[string]string) (item, map[string]string) {
			if row["name"] == "" {
				return item{}, map[string]string{"name": "required"}
			}
			return item{Name: row["name"], Labels: map[string]string{"o": row["o"]}}, nil
		},
		Find: func(_ context.Context, _ pgx.Tx, next item) (item, bool, error) {
			cur, ok := db[next.Name]
			return cur, ok, nil
		},
		Merge: func(cur, next item) (item, map[string]string) {
			if next.Labels["o"] == "forbidden" {
				return cur, map[string]string{"o": "no"}
			}
			cur.Labels = next.Labels
			return cur, nil
		},
		Insert: func(_ context.Context, _ pgx.Tx, next item) error { inserted = append(inserted, next.Name); return nil },
		Update: func(_ context.Context, _ pgx.Tx, _, merged item, diff map[string]any) error {
			updated, lastDiff = append(updated, merged.Name), diff
			return nil
		},
	})
	if k.Code() != "items" || k.Permission() != "item:write" || len(k.Modes()) != 2 {
		t.Fatal("metadata")
	}
	ctx := context.Background()
	up := module.ImportRequest{Mode: module.ImportUpsert}
	for _, c := range []struct {
		req    module.ImportRequest
		row    map[string]string
		action string
		errCol string
	}{
		{up, map[string]string{"name": "new"}, "create", ""},
		{up, map[string]string{"name": "old", "o": "a"}, "unchanged", ""},
		{up, map[string]string{"name": "old", "o": "b"}, "update", ""},
		{up, map[string]string{"name": "old", "o": "forbidden"}, "", "o"},
		{module.ImportRequest{Mode: module.ImportCreateOnly}, map[string]string{"name": "old", "o": "b"}, "", "name"},
		{up, map[string]string{}, "", "name"},
	} {
		p, err := k.ValidateRowV2(ctx, c.req, c.row)
		if err != nil || (c.errCol == "" && (len(p.Errors) > 0 || p.Action != c.action)) || (c.errCol != "" && p.Errors[c.errCol] == "") {
			t.Errorf("%v %v: %+v %v", c.req.Mode, c.row, p, err)
		}
	}
	if errs, _ := k.ValidateRow(ctx, map[string]string{"name": "old"}); errs["name"] != "Record already exists" {
		t.Fatalf("legacy ValidateRow is create_only: %v", errs)
	}
	for _, row := range []map[string]string{{"name": "new"}, {"name": "old", "o": "a"}, {"name": "old", "o": "b"}} {
		if err := k.CommitRowV2(ctx, nil, up, row); err != nil {
			t.Fatal(err)
		}
	}
	if strings.Join(inserted, ",") != "new" || strings.Join(updated, ",") != "old" || lastDiff["after"].(map[string]any)["labels"] == nil {
		t.Fatalf("commit: inserted %v updated %v diff %v", inserted, updated, lastDiff)
	}
	if err := k.CommitRowV2(ctx, nil, up, map[string]string{"name": "old", "o": "forbidden"}); err == nil {
		t.Fatal("a row that became invalid must fail the commit")
	}
}
