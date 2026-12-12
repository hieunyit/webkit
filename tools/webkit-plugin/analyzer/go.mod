// Separate module so golang.org/x/tools stays out of the framework's go.mod (the root module is what projects import).
module github.com/hieunyit/webkit/tools/webkit-plugin/analyzer

go 1.26.0

require golang.org/x/tools v0.54.0

require (
	golang.org/x/mod v0.44.0 // indirect
	golang.org/x/sync v0.25.0 // indirect
)
