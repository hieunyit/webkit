package besteffort

import (
	"context"
	"encoding/json"
)

// Decode reads a stored JSON value that is only displayed or echoed (CQ-05). A value that no longer has the expected
// shape yields the zero value of T, never a partly filled one, and is logged and counted as OpStoredDecode with kind
// naming the column. An empty raw is the zero value. A value that decides what the code does must not use this: return
// the error instead.
func Decode[T any](ctx context.Context, kind string, raw []byte, attrs ...any) T {
	var v T
	if len(raw) == 0 {
		return v
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		Do(ctx, OpStoredDecode, err, append([]any{"kind", kind}, attrs...)...)
		var zero T
		return zero
	}
	return v
}
