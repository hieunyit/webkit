package httpx

import (
	"net/http"

	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/module"
)

// RequireActor returns the authenticated Actor of r, or a 401 problem when the request carries none.
func RequireActor(r *http.Request) (module.Actor, error) {
	a, ok := module.ActorFrom(r.Context())
	if !ok {
		return module.Actor{}, apierr.Unauthenticated()
	}
	return a, nil
}
