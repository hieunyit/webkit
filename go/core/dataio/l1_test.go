package dataio

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/module"
)

type l1Legacy struct{ validated, committed int }

func (k *l1Legacy) Code() string                { return "legacy" }
func (k *l1Legacy) Permission() string          { return "" }
func (k *l1Legacy) Columns() []module.ColumnDef { return nil }
func (k *l1Legacy) ValidateRow(context.Context, map[string]string) (map[string]string, error) {
	k.validated++
	return nil, nil
}
func (k *l1Legacy) CommitRow(context.Context, pgx.Tx, map[string]string) error {
	k.committed++
	return nil
}

type l1V2 struct {
	l1Legacy
	req module.ImportRequest
}

func (k *l1V2) Modes() []string { return []string{module.ImportCreateOnly, module.ImportUpsert} }
func (k *l1V2) ValidateRowV2(_ context.Context, req module.ImportRequest, _ map[string]string) (module.ImportRowPlan, error) {
	k.req = req
	return module.ImportRowPlan{Action: "update"}, nil
}
func (k *l1V2) CommitRowV2(_ context.Context, _ pgx.Tx, req module.ImportRequest, _ map[string]string) error {
	k.req = req
	return nil
}

type l1V2Insert struct{ l1V2 }

func (k *l1V2Insert) Modes() []string { return []string{module.ImportCreateOnly} }

// L1 (X2): ImportKindV2 gets mode/scope/params and reports row actions; legacy kinds keep ValidateRow/CommitRow.
func TestL_X2_ImportKindV2Dispatch(t *testing.T) {
	ctx := context.Background()
	leg := &l1Legacy{}
	if _, act, _ := validateRow(ctx, leg, module.ImportRequest{}, nil); act != "" || leg.validated != 1 {
		t.Fatal("legacy validate")
	}
	_ = commitRow(ctx, nil, leg, module.ImportRequest{}, nil)
	if leg.committed != 1 || !SupportsMode(leg, module.ImportUpsert) {
		t.Fatal("legacy commit / modes")
	}
	v2 := &l1V2{}
	req := module.ImportRequest{Mode: module.ImportUpsert, Params: map[string]any{"a": 1.0}}
	if _, act, _ := validateRow(ctx, v2, req, nil); act != "update" || v2.req.Mode != module.ImportUpsert || v2.validated != 0 {
		t.Fatal("v2 validate")
	}
	_ = commitRow(ctx, nil, v2, req, nil)
	if v2.committed != 0 || v2.req.Params["a"] != 1.0 {
		t.Fatal("v2 commit")
	}
	if SupportsMode(&l1V2Insert{}, module.ImportUpsert) || !SupportsMode(&l1V2Insert{}, module.ImportCreateOnly) {
		t.Fatal("v2 modes")
	}
}
