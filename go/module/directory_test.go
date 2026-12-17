package module_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/module"
)

func TestPR10_ClampLimit(t *testing.T) {
	for _, c := range [][3]int{{0, 100, 50}, {-1, 100, 50}, {1, 100, 1}, {100, 100, 100}, {101, 100, 100}, {0, 20, 20}, {300, 200, 200}} {
		if got := module.ClampLimit(c[0], c[1]); got != c[2] {
			t.Errorf("ClampLimit(%d, %d) = %d, want %d", c[0], c[1], got, c[2])
		}
	}
}

func TestPR10_BatchLoad(t *testing.T) {
	ctx := context.Background()
	a, b, c := uuid.New(), uuid.New(), uuid.New()
	var calls [][]uuid.UUID
	fetch := func(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]string, error) {
		calls = append(calls, ids)
		out := map[uuid.UUID]string{}
		for _, id := range ids {
			if id != c { // c has no row
				out[id] = id.String()[:4]
			}
		}
		return out, nil
	}
	got, err := module.BatchLoad(ctx, []uuid.UUID{a, b, a, uuid.Nil, c, b}, 2, fetch)
	if err != nil || len(got) != 2 || got[a] == "" || got[b] == "" {
		t.Fatalf("BatchLoad: %v %v", got, err)
	}
	if len(calls) != 2 || len(calls[0]) != 2 || len(calls[1]) != 1 {
		t.Fatalf("chunks: %v (want [a b] [c]: deduplicated, nil dropped)", calls)
	}
	calls = nil
	if m, err := module.BatchLoad(ctx, nil, 0, fetch); err != nil || len(m) != 0 || len(calls) != 0 {
		t.Fatalf("empty: %v %v %v", m, err, calls)
	}
	boom := errors.New("boom")
	n := 0
	_, err = module.BatchLoad(ctx, []int{1, 2, 3}, 1, func(context.Context, []int) (map[int]int, error) { n++; return nil, boom })
	if !errors.Is(err, boom) || n != 1 {
		t.Fatalf("stops at the first error: %v after %d calls", err, n)
	}
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := module.BatchLoad(cctx, []int{1}, 1, func(context.Context, []int) (map[int]int, error) { return nil, nil }); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled ctx: %v", err)
	}
	if _, err := module.LoadUsers(ctx, nil, []uuid.UUID{a}); !errors.Is(err, module.ErrUnavailable) {
		t.Fatalf("LoadUsers without a directory: %v", err)
	}
}

func TestPR10_StatsRangeResolve(t *testing.T) {
	now := time.Date(2026, 12, 18, 15, 4, 5, 0, time.FixedZone("ICT", 7*3600)) // 08:04 UTC
	d := func(y int, m time.Month, day int) time.Time { return time.Date(y, m, day, 0, 0, 0, 0, time.UTC) }
	for name, c := range map[string]struct {
		r        module.StatsRange
		from, to time.Time
		bad      bool
	}{
		"default: 30 days up to today": {module.StatsRange{}, d(2026, 11, 19), d(2026, 12, 19), false},
		"from only":                    {module.StatsRange{From: d(2026, 1, 1)}, d(2026, 1, 1), d(2026, 1, 31), false},
		"to only, midnight":            {module.StatsRange{To: d(2026, 2, 1)}, d(2026, 1, 2), d(2026, 2, 1), false},
		"to with a time: day included": {module.StatsRange{From: d(2026, 1, 1), To: d(2026, 1, 1).Add(time.Hour)}, d(2026, 1, 1), d(2026, 1, 2), false},
		"from truncated to UTC day":    {module.StatsRange{From: d(2026, 1, 5).Add(23 * time.Hour), To: d(2026, 1, 7)}, d(2026, 1, 5), d(2026, 1, 7), false},
		"366 days":                     {module.StatsRange{From: d(2024, 1, 1), To: d(2025, 1, 1)}, d(2024, 1, 1), d(2025, 1, 1), false},
		"367 days":                     {module.StatsRange{From: d(2024, 1, 1), To: d(2025, 1, 2)}, time.Time{}, time.Time{}, true},
		"empty":                        {module.StatsRange{From: d(2026, 1, 1), To: d(2026, 1, 1)}, time.Time{}, time.Time{}, true},
		"reversed":                     {module.StatsRange{From: d(2026, 1, 2), To: d(2026, 1, 1)}, time.Time{}, time.Time{}, true},
	} {
		from, to, err := c.r.Resolve(now)
		if c.bad {
			if !errors.Is(err, module.ErrInvalidArgument) {
				t.Errorf("%s: %v, want ErrInvalidArgument", name, err)
			}
			continue
		}
		if err != nil || !from.Equal(c.from) || !to.Equal(c.to) || from.Location() != time.UTC {
			t.Errorf("%s: [%s, %s) %v, want [%s, %s)", name, from, to, err, c.from, c.to)
		}
	}
}

func TestPR10_DirectoryZeroValue(t *testing.T) {
	var d module.Deps
	if d.Directory.Available() || d.CoreStats != nil {
		t.Fatal("zero Deps has a directory")
	}
	if (module.Page[int]{Next: "x"}).HasMore() != true || (module.Page[int]{}).HasMore() {
		t.Fatal("HasMore")
	}
}
