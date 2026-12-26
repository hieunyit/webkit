package batch_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/batch"
)

func ExampleHandler() {
	var deps module.Deps // the module's Deps, from Init
	h := batch.Handler(batch.Spec[batch.None]{
		Deps:       func() module.Deps { return deps },
		Max:        2,
		Permission: "item:write",
		Apply: func(ctx context.Context, tx pgx.Tx, id uuid.UUID, _ *batch.None) (*module.Change, error) {
			return &module.Change{Audit: module.AuditEntry{Action: "item.update", TargetType: "item", TargetID: id}}, nil
		},
	})
	// The request is checked before any transaction: three ids exceed Max.
	body := fmt.Sprintf(`{"ids":["%s","%s","%s"]}`, uuid.New(), uuid.New(), uuid.New())
	r := httptest.NewRequest(http.MethodPost, "/api/v1/items:batchUpdate", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h(w, r)
	fmt.Println(w.Code, strings.Contains(w.Body.String(), `"code":"batch_too_large"`))
	// Output: 422 true
}
