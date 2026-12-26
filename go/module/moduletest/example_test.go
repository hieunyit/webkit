package moduletest_test

import (
	"errors"
	"fmt"

	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/module/moduletest"
)

func ExampleNewCapabilities() {
	caps := moduletest.NewCapabilities(module.CapUsersDirectory)
	deps := module.Deps{Capabilities: caps.Set()}
	fmt.Println(deps.Capabilities.Require(module.CapUsersDirectory))

	caps.Revoke(module.CapUsersDirectory) // as an administrator revoking the approval
	err := deps.Capabilities.Require(module.CapUsersDirectory)
	fmt.Println(errors.Is(err, module.ErrPermissionDenied))
	// Output:
	// <nil>
	// true
}
