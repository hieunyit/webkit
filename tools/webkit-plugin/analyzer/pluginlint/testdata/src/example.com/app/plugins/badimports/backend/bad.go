package backend

import (
	"database/sql" // want `import "database/sql" is forbidden in plugins`
	"go/build"     // want `import "go/build" is forbidden in plugins`
	"go/parser"    // want `import "go/parser" is forbidden in plugins`
	"os/exec"      // want `import "os/exec" is forbidden in plugins`
	"plugin"       // want `import "plugin" is forbidden in plugins`
	"syscall"      // want `import "syscall" is forbidden in plugins`
	"unsafe"       // want `import "unsafe" is forbidden in plugins`
	_ "unsafe"     // want `import "unsafe" is forbidden in plugins`

	"example.com/app/plugins/other/backend" // want `reaches into plugin "other"`
)

//go:linkname evil runtime.evil // want `//go:linkname is not allowed in plugins`

var (
	_ = build.Default
	_ = parser.ParseFile
	_ = sql.ErrNoRows
	_ = exec.Command
	_ = plugin.Open
	_ = syscall.Getpid
	_ = unsafe.Sizeof(0)
	_ = backend.Hello
)
