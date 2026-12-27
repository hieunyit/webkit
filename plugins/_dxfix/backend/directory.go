package backend

// Owner names through the Directory SDK (docs/en/guides/core-api/directory.md): plugin.yaml declares
// capabilities.use: [iam.directory] (core_api.users_public + users_directory, no e-mail), so the plugin role may read
// user names; module.UserNames reads every owner of a page in one batched query (chunks of
// module.DirectoryMaxBatch ids), never one query per row.

import (
	"context"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/module"
)

// ownerOf is the user who makes the request (nil for a service account): the owner of a new record.
func ownerOf(ctx context.Context) *uuid.UUID {
	if a, ok := module.ActorFrom(ctx); ok && a.SubjectType == "user" && a.ID != uuid.Nil {
		return &a.ID
	}
	return nil
}

// withOwnerNames sets OwnerName on every item whose owner the directory knows. The directory exists for an isolated
// plugin only (Deps.Directory is zero for a trusted plugin and in testkit.NewWithDB): there the names stay null. A
// directory error (e.g. the approval of iam.directory was withdrawn: module.ErrPermissionDenied) is returned.
func withOwnerNames(ctx context.Context, dir module.Directory, items []Item) error {
	if !dir.Available() {
		return nil
	}
	ids := make([]uuid.UUID, 0, len(items))
	for _, it := range items {
		if it.OwnerID != nil {
			ids = append(ids, *it.OwnerID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	names, err := module.UserNames(ctx, dir.Users, ids)
	if err != nil {
		return err
	}
	for i := range items {
		if items[i].OwnerID == nil {
			continue
		}
		if name, ok := names[*items[i].OwnerID]; ok {
			items[i].OwnerName = &name
		}
	}
	return nil
}

// withOwnerName is withOwnerNames for one item.
func (m *Module) withOwnerName(ctx context.Context, it Item) (Item, error) {
	items := []Item{it}
	err := withOwnerNames(ctx, m.deps.Directory, items)
	return items[0], err
}
