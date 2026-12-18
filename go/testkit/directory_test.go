package testkit_test

import (
	"context"
	"testing"

	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/module/moduletest"
	"github.com/hieunyit/webkit/go/testkit"
)

// TestA6_CompatWrappers: the PR-10 names keep working and are the moduletest types.
func TestA6_CompatWrappers(t *testing.T) {
	d := testkit.NewDirectory()
	isModuletestDirectory(d)
	an := d.AddUser("Nguyễn Văn An")
	pg, err := d.Directory().Users.Search(context.Background(), "an", module.PageRequest{})
	if err != nil || len(pg.Items) != 1 || pg.Items[0].ID != an.ID {
		t.Fatalf("search: %+v %v", pg, err)
	}
	if testkit.FoldName("Đặng") != "dang" {
		t.Fatal("FoldName")
	}
	var _ module.CoreStats = &testkit.CoreStats{}
}

func isModuletestDirectory(*moduletest.Directory) {} // compile-time check: the wrapper type is the moduletest one
