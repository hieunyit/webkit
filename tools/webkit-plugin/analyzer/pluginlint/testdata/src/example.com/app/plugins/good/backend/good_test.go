package backend

import "os"

// tests are not linked into the server: env reads are allowed here.
var _ = os.Getenv("WEBKIT_TEST_DB")
