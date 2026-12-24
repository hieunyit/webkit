// Package webkithook lets framework packages outside go/webkit (go/testkit) reach unexported App settings without
// growing the public API. go/webkit fills the hooks in its init; they are nil only when go/webkit is not linked.
package webkithook

import "net/http"

// SetRouteIdempotency installs mw as the Idempotency-Key middleware of every route of app (a *webkit.App), the
// per-route position Serve uses: inside the permission guard, honouring module.NoReplayStore and TransactionalReplay.
// Call it before Build.
var SetRouteIdempotency func(app any, mw func(http.Handler) http.Handler)
