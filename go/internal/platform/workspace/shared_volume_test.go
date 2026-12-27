package workspace_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/hieunyit/webkit/go/internal/platform/workspace"
)

// R-10: two pods (two Managers, one deployment name) on one shared volume. Starting is safe (the second pod accepts the
// marker the first one wrote) but the pods share every plugin directory, so a purge or sweep of one pod removes the
// files of the other. That is the documented limit: use one volume per pod (docs/vi/runbook.md, section 2.0b).
func TestR10_SharedVolumeTwoPods(t *testing.T) {
	dir := t.TempDir()
	cfg := func(known func(string) bool) workspace.Config {
		return workspace.Config{Dir: dir, Deployment: "prod", Known: known}
	}
	podA := mustNew(t, cfg(func(id string) bool { return id == "alpha" || id == "beta" }))
	// pod B runs the previous build, which does not contain plugin beta
	podB := mustNew(t, cfg(func(id string) bool { return id == "alpha" }))
	if podA.Path("alpha") != podB.Path("alpha") {
		t.Fatalf("one deployment name, one directory expected: %s vs %s", podA.Path("alpha"), podB.Path("alpha"))
	}
	mustExist(t, filepath.Join(dir, workspace.ManagedDir, "prod", workspace.MarkerFile))

	write(t, podA.For("alpha"), "a.txt", "from A")
	write(t, podA.For("beta"), "b.txt", "from A")
	mustExist(t, filepath.Join(podB.Path("alpha"), "a.txt")) // the same bytes on both pods

	// pod B does not know beta: its sweep removes the directory pod A still uses
	if _, err := podB.Sweep(time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(podA.Path("beta")); !os.IsNotExist(err) {
		t.Fatalf("shared volume: a sweep of pod B is expected to remove pod A's beta directory (the known limit): %v", err)
	}
	mustExist(t, filepath.Join(podA.Path("alpha"), "a.txt"))

	// a purge on one pod (plugin disabled there) removes the files the other pod holds
	if err := podB.Purge("alpha"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(podA.Path("alpha"), "a.txt")); !os.IsNotExist(err) {
		t.Fatalf("shared volume: a purge of pod B is expected to remove pod A's files (the known limit): %v", err)
	}
}

// One volume per pod (the recommended layout): the same operations do not reach the other pod.
func TestR10_VolumePerPodIsolated(t *testing.T) {
	known := func(id string) bool { return id == "alpha" }
	podA := mustNew(t, workspace.Config{Dir: t.TempDir(), Deployment: "prod", Known: known})
	podB := mustNew(t, workspace.Config{Dir: t.TempDir(), Deployment: "prod", Known: known})
	write(t, podA.For("alpha"), "a.txt", "A")
	write(t, podB.For("alpha"), "a.txt", "B")
	if err := podB.Purge("alpha"); err != nil {
		t.Fatal(err)
	}
	mustExist(t, filepath.Join(podA.Path("alpha"), "a.txt"))
}
