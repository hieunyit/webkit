package testkit

// PR-10 compatibility wrappers: the in-memory Directory and CoreStats fakes moved to go/module/moduletest (plan v2
// A6), a light package that does not pull in the core. These aliases keep existing plugin tests compiling; new tests
// import moduletest directly and use go/testkit only for the database and the application lifecycle.

import "github.com/hieunyit/webkit/go/module/moduletest"

// FoldName is moduletest.FoldName.
func FoldName(s string) string { return moduletest.FoldName(s) }

// Directory is moduletest.Directory.
type Directory = moduletest.Directory

// NewDirectory is moduletest.NewDirectory.
func NewDirectory() *Directory { return moduletest.NewDirectory() }

// CoreStats is moduletest.CoreStats.
type CoreStats = moduletest.CoreStats
