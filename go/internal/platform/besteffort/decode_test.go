package besteffort_test

import (
	"context"
	"testing"

	dto "github.com/prometheus/client_model/go"

	"github.com/hieunyit/webkit/go/internal/platform/besteffort"
	"github.com/hieunyit/webkit/go/internal/platform/metrics"
)

func TestCQ05_Decode(t *testing.T) {
	count := func() float64 {
		var m dto.Metric
		if err := metrics.BestEffortFailures.WithLabelValues(metrics.OpStoredDecode).Write(&m); err != nil {
			t.Fatal(err)
		}
		return m.GetCounter().GetValue()
	}
	type row struct{ A, B string }
	ctx := context.Background()
	before := count()
	if got := besteffort.Decode[row](ctx, "test", []byte(`{"A":"a","B":"b"}`)); got != (row{"a", "b"}) {
		t.Fatalf("valid: %+v", got)
	}
	if got := besteffort.Decode[row](ctx, "test", nil); got != (row{}) || count() != before {
		t.Fatalf("empty: %+v counted=%v", got, count()-before)
	}
	// A is decoded before B fails: the result must not keep it.
	if got := besteffort.Decode[row](ctx, "test", []byte(`{"A":"a","B":1}`)); got != (row{}) || count() != before+1 {
		t.Fatalf("damaged: %+v counted=%v", got, count()-before)
	}
}
