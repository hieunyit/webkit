package rbac

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/internal/platform/httpx"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/pagination"
)

func filterHash(parts ...string) string { return pagination.FilterHash(parts...) }

func decodeJSON(r *http.Request, v any) error { return httpx.DecodeMergePatch(r, v) }

// ParseScopeQuery parses "module.kind:id" or "module:kind:id". Returns nil, nil for empty string.
// Returns isGlobal=true when raw == "global".
func ParseScopeQuery(raw string) (ref *module.ScopeRef, isGlobal bool, err error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, false, nil
	}
	if raw == "global" {
		return nil, true, nil
	}
	if left, idStr, ok := strings.Cut(raw, ":"); ok && strings.Contains(left, ".") && !strings.Contains(idStr, ":") {
		mod, kind, ok2 := strings.Cut(left, ".")
		id, e := uuid.Parse(idStr)
		if !ok2 || mod == "" || kind == "" || e != nil {
			return nil, false, apierr.InvalidRequest("scope must be <module>.<type>:<id>")
		}
		return &module.ScopeRef{Module: mod, Kind: kind, ID: id}, false, nil
	}
	parts := strings.Split(raw, ":")
	if len(parts) == 3 {
		id, e := uuid.Parse(parts[2])
		if parts[0] == "" || parts[1] == "" || e != nil {
			return nil, false, apierr.InvalidRequest("scope must be <module>.<type>:<id>")
		}
		return &module.ScopeRef{Module: parts[0], Kind: parts[1], ID: id}, false, nil
	}
	return nil, false, apierr.InvalidRequest("scope must be <module>.<type>:<id>")
}

func newID() uuid.UUID {
	id, err := uuid.NewV7()
	if err != nil {
		return uuid.New()
	}
	return id
}

// optionalTime is a merge-patch timestamp member: Set reports that the key was present, Value is nil for null.
type optionalTime struct {
	Set   bool
	Value *time.Time
}

func (o *optionalTime) UnmarshalJSON(b []byte) error {
	o.Set = true
	if string(b) == "null" {
		o.Value = nil
		return nil
	}
	var t time.Time
	if err := json.Unmarshal(b, &t); err != nil {
		return err
	}
	o.Value = &t
	return nil
}
