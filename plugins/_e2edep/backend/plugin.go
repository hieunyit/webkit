//go:build e2e

// Package backend is the e2e-only plugin that requires inventory (dependency-block flow of the real e2e).
package backend

import (
	"net/http"

	"github.com/hieunyit/webkit/go/module"
	e2edep "github.com/hieunyit/webkit/plugins/_e2edep"
)

type plugin struct{ module.Base }

// New is the constructor named in plugin.yaml.
func New() module.Plugin { return plugin{} }

func (plugin) Name() string     { return "e2edep" }
func (plugin) Manifest() []byte { return e2edep.Manifest }

func (plugin) Permissions() []module.Permission {
	return []module.Permission{module.Perm("e2edep:read", "Xem báo cáo", "Read report", module.RoleOwner)}
}

func (plugin) Routes(r module.Router) {
	r.GET("/e2edep", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) },
		module.Require("e2edep:read"), module.Summary("Report"))
}
