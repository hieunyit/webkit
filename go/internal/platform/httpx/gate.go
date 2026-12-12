package httpx

import (
	"net/http"

	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
)

// Gate wraps h so it answers 404 (not_found, as if the route did not exist) while enabled() is false.
// Components use it to switch routes off with a webkit.yaml feature flag (spec 8.1 features.*): the flag is only
// known at Init, after Routes() ran, so it is evaluated per request.
func Gate(enabled func() bool, h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if enabled != nil && !enabled() {
			Fail(w, r, apierr.NotFound())
			return
		}
		h(w, r)
	}
}
