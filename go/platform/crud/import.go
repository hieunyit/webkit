package crud

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/module"
)

// ImportSpec describes a CSV import keyed by a natural key (L4). ImportKind turns it into a module.ImportKindV2
// with modes create_only and upsert: the module says how to parse a row, find the existing record, merge and
// write; the adapter decides create / update / unchanged, re-plans each row inside the commit transaction (rows
// may have changed since the preview) and implements the legacy ValidateRow / CommitRow as create_only.
type ImportSpec[T any] struct {
	Code, Permission string
	Columns          []module.ColumnDef
	// KeyColumn is the column reported when a row's key already exists in create_only mode, with ExistsMessage
	// (default "Record already exists").
	KeyColumn, ExistsMessage string
	// Parse validates a row into the record it would create; errors are keyed by column.
	Parse func(ctx context.Context, req module.ImportRequest, row map[string]string) (T, map[string]string)
	// Find returns the existing record with next's natural key. tx is nil during the preview (read outside any
	// transaction) and the commit transaction during the commit.
	Find func(ctx context.Context, tx pgx.Tx, next T) (cur T, found bool, err error)
	// Merge (upsert only) returns cur updated from next, or errors when next may not update cur (other scope,
	// immutable field). The row is "unchanged" when Diff(cur, merged, DiffFields...) is empty.
	Merge      func(cur, next T) (T, map[string]string)
	DiffFields []string
	// Insert and Update write in the commit transaction together with their audit entry (Deps.Record).
	Insert func(ctx context.Context, tx pgx.Tx, next T) error
	Update func(ctx context.Context, tx pgx.Tx, cur, merged T, diff map[string]any) error
}

// ImportKind adapts s to module.ImportKindV2 (put it in Extensions.ImportKinds).
func ImportKind[T any](s ImportSpec[T]) module.ImportKindV2 { return importKind[T]{s} }

type importKind[T any] struct{ s ImportSpec[T] }

func (k importKind[T]) Code() string                { return k.s.Code }
func (k importKind[T]) Permission() string          { return k.s.Permission }
func (k importKind[T]) Columns() []module.ColumnDef { return k.s.Columns }
func (k importKind[T]) Modes() []string {
	return []string{module.ImportCreateOnly, module.ImportUpsert}
}

func (k importKind[T]) ValidateRow(ctx context.Context, row map[string]string) (map[string]string, error) {
	p, err := k.ValidateRowV2(ctx, module.ImportRequest{Mode: module.ImportCreateOnly}, row)
	return p.Errors, err
}

func (k importKind[T]) CommitRow(ctx context.Context, tx pgx.Tx, row map[string]string) error {
	return k.CommitRowV2(ctx, tx, module.ImportRequest{Mode: module.ImportCreateOnly}, row)
}

func (k importKind[T]) ValidateRowV2(ctx context.Context, req module.ImportRequest, row map[string]string) (module.ImportRowPlan, error) {
	p, err := k.plan(ctx, nil, req, row)
	return p.ImportRowPlan, err
}

func (k importKind[T]) CommitRowV2(ctx context.Context, tx pgx.Tx, req module.ImportRequest, row map[string]string) error {
	p, err := k.plan(ctx, tx, req, row)
	switch {
	case err != nil:
		return err
	case len(p.Errors) > 0:
		return fmt.Errorf("import %s: row no longer valid: %v", k.s.Code, p.Errors)
	case p.Action == "create":
		return k.s.Insert(ctx, tx, p.next)
	case p.Action == "update":
		return k.s.Update(ctx, tx, p.cur, p.next, p.diff)
	}
	return nil // unchanged
}

type rowPlan[T any] struct {
	module.ImportRowPlan
	cur, next T
	diff      map[string]any
}

func (k importKind[T]) plan(ctx context.Context, tx pgx.Tx, req module.ImportRequest, row map[string]string) (p rowPlan[T], err error) {
	var errs map[string]string
	p.next, errs = k.s.Parse(ctx, req, row)
	if errs == nil {
		errs = map[string]string{}
	}
	p.Action = "create"
	cur, found, err := k.s.Find(ctx, tx, p.next)
	if err != nil {
		return p, err
	}
	if found {
		p.cur = cur
		if req.Mode != module.ImportUpsert {
			errs[k.s.KeyColumn] = k.s.ExistsMessage
			if errs[k.s.KeyColumn] == "" {
				errs[k.s.KeyColumn] = "Record already exists"
			}
		} else if merged, merrs := k.s.Merge(cur, p.next); len(merrs) > 0 {
			for c, m := range merrs {
				errs[c] = m
			}
		} else if p.next, p.diff = merged, Diff(cur, merged, k.s.DiffFields...); p.diff == nil {
			p.Action = "unchanged"
		} else {
			p.Action = "update"
		}
	}
	if len(errs) > 0 {
		p.Errors = errs
	}
	return p, nil
}
