// Package hello is the smallest possible webkit module: no database, one permission, one route.
// Wire it with webkit.New(cfg).Use(hello.Module()).Run() (see cmd/hello for a runnable main).
package hello

import (
	"encoding/json"
	"net/http"

	"github.com/hieunyit/webkit/go/module"
)

type helloModule struct{ module.Base }

// Module returns the hello module.
func Module() module.Module { return &helloModule{} }

func (*helloModule) Name() string { return "hello" }

func (*helloModule) Permissions() []module.Permission {
	return []module.Permission{{
		Code:         "greeting:read",
		Description:  module.I18n{"vi": "Xem lời chào", "en": "Read greetings"},
		DefaultRoles: []string{module.RoleOwner, module.RoleEditor, module.RoleViewer},
	}}
}

func (*helloModule) Routes(r module.Router) {
	r.GET("/hello", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"message": "hello"})
	}, module.Require("greeting:read"), module.Summary("Say hello"))
}
