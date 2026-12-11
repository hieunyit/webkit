// Command server is the webkit reference binary: the core + examples/inventory.
// Same shape as a generated project (spec 4.1); CLI: serve|migrate|create-admin|reset-mfa|anonymize-copy|routes.
package main

import (
	"github.com/hieunyit/webkit/examples/inventory"
	"github.com/hieunyit/webkit/go/webkit"
)

func main() {
	app := webkit.New(webkit.MustLoadConfig())
	app.Use(inventory.Module()).CSVList("/resources", "")
	app.Run()
}
