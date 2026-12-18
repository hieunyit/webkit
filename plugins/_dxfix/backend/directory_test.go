package backend

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/module/moduletest"
)

// Owner names come from the Directory SDK, here its in-memory fake (moduletest.NewDirectory): no database needed.
func TestOwnerNames(t *testing.T) {
	ctx := context.Background()
	dir := moduletest.NewDirectory()
	an := dir.AddUser("Nguyễn Văn An")
	gone := uuid.New() // not (or no longer) in the directory
	items := []Item{{OwnerID: &an.ID}, {OwnerID: &an.ID}, {OwnerID: &gone}, {}}
	if err := withOwnerNames(ctx, dir.Directory(), items); err != nil {
		t.Fatal(err)
	}
	if items[0].OwnerName == nil || *items[0].OwnerName != an.Name || items[1].OwnerName == nil {
		t.Fatalf("owner names not set: %+v", items)
	}
	if items[2].OwnerName != nil || items[3].OwnerName != nil {
		t.Fatalf("unknown or missing owner must stay null: %+v", items[2:])
	}
	if dir.Calls() != 1 {
		t.Fatalf("%d directory calls for one page, want 1 (batched)", dir.Calls())
	}
}

func TestOwnerNamesWithoutDirectory(t *testing.T) {
	items := []Item{{OwnerID: new(uuid.UUID)}}
	// Deps.Directory is zero outside an isolated plugin: no names, no error.
	if err := withOwnerNames(context.Background(), module.Directory{}, items); err != nil || items[0].OwnerName != nil {
		t.Fatalf("got %v, %+v", err, items[0])
	}
}

func TestOwnerNamesPermissionDenied(t *testing.T) {
	dir := moduletest.NewDirectory()
	an := dir.AddUser("An")
	dir.Deny("users_directory", "users_public") // what the plugin role sees without an approved iam.directory
	err := withOwnerNames(context.Background(), dir.Directory(), []Item{{OwnerID: &an.ID}})
	if !errors.Is(err, module.ErrPermissionDenied) {
		t.Fatalf("got %v, want module.ErrPermissionDenied", err)
	}
}
