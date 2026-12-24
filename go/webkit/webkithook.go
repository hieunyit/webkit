package webkit

import (
	"net/http"

	"github.com/hieunyit/webkit/go/internal/webkithook"
)

func init() {
	webkithook.SetRouteIdempotency = func(app any, mw func(http.Handler) http.Handler) {
		app.(*App).idempotency = mw
	}
}
