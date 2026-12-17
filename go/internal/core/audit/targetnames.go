package audit

import (
	"context"
	"log/slog"

	"github.com/google/uuid"
)

// targetNameSQL gives, per core target type, the query returning (id, display name) for a set of ids, or "" for
// other types. The name is the current one (an event keeps only the id): a renamed object shows its new name, a
// deleted one its id. Plugin and other types keep the id; the UI then shows the type and a short id.
func targetNameSQL(targetType string) string {
	var table string
	switch targetType {
	case "user":
		return `SELECT id, COALESCE(NULLIF(name, ''), email) FROM core.users WHERE id = ANY($1)`
	case "group":
		table = "core.groups"
	case "role":
		table = "core.roles"
	case "service_account":
		table = "core.service_accounts"
	case "api_token":
		table = "core.api_tokens"
	case "report":
		table = "core.reports"
	default:
		return ""
	}
	return "SELECT id, name FROM " + table + " WHERE id = ANY($1)"
}

// resolveTargetNames fills TargetName of the events whose target is a known core object: one query per type, at
// most one page of ids. A failed lookup is logged and leaves the ids (the list must not fail on a display name).
func (s *Service) resolveTargetNames(ctx context.Context, items []Event) {
	if s.DB == nil || len(items) == 0 {
		return
	}
	ids := map[string][]uuid.UUID{}
	for _, e := range items {
		if e.TargetID != nil && targetNameSQL(e.TargetType) != "" {
			ids[e.TargetType] = append(ids[e.TargetType], *e.TargetID)
		}
	}
	names := map[string]map[uuid.UUID]string{}
	for typ, list := range ids {
		rows, err := s.DB.Query(ctx, targetNameSQL(typ), list)
		if err != nil {
			slog.WarnContext(ctx, "audit: target names", "target_type", typ, "err", err)
			continue
		}
		byID := map[uuid.UUID]string{}
		for rows.Next() {
			var id uuid.UUID
			var name string
			if rows.Scan(&id, &name) == nil && name != "" {
				byID[id] = name
			}
		}
		if err := rows.Err(); err != nil {
			slog.WarnContext(ctx, "audit: target names", "target_type", typ, "err", err)
		}
		rows.Close()
		names[typ] = byID
	}
	for i := range items {
		if e := &items[i]; e.TargetID != nil {
			e.TargetName = names[e.TargetType][*e.TargetID]
		}
	}
}
