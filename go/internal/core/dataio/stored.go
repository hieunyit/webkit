package dataio

import (
	"encoding/json"
	"fmt"
)

const unreadableParams = "stored import parameters are unreadable"

// decodeStored reads a JSONB column written by this package (CQ-04). A value that no longer has the expected shape is
// damaged data: the error carries msg as its public text (stored on a failed job) and the decode cause for the log.
// The result is then the zero value, never a partly filled one. A stored null is valid and yields the zero value.
func decodeStored[T any](raw []byte, msg string) (T, error) {
	var v T
	if err := json.Unmarshal(raw, &v); err != nil {
		var zero T
		return zero, fmt.Errorf("%w: %w", publicMsg(msg), err)
	}
	return v, nil
}
