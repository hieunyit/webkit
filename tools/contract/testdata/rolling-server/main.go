// Command rolling-server is the server of the rolling-upgrade test (tools/contract/rolling-upgrade.sh): the core, the
// inventory plugin and a fixture plugin with runner routes and one job (plugin.yaml). The script builds it from
// the working tree and, copied into the baseline tree, from the baseline: use only API that the baseline already has.
// Being under testdata it is never part of `./...` or of a production build.
package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/webkit"
	inventorybackend "github.com/hieunyit/webkit/plugins/inventory/backend"
)

//go:embed plugin.yaml
var manifest []byte

func main() {
	app := webkit.New(webkit.MustLoadConfig())
	app.UsePlugin(inventorybackend.New(), &plugin{})
	app.Run()
}

type plugin struct {
	module.Base
	deps module.Deps
}

func (*plugin) Name() string     { return "rollfix" }
func (*plugin) Manifest() []byte { return manifest }

func (p *plugin) Init(_ context.Context, d module.Deps) error {
	p.deps = d
	return nil
}

func (*plugin) Permissions() []module.Permission {
	return []module.Permission{
		module.Perm("rollfix:runner", "Runner", "Runner", module.RoleOwner),
		module.Perm("rollfix:manage", "Manage runners", "Manage runners", module.RoleOwner),
	}
}

func (p *plugin) Routes(r module.Router) {
	r.POST("/rollfix/claim", p.claim, module.MachineOnly("rollfix:runner"), module.Summary("Runner claim"))
	r.POST("/rollfix/enroll", p.enroll, module.Require("rollfix:manage"),
		module.ScopeFromBody("scope_id", "rollfix", "group"), module.TransactionalReplay(), module.Summary("Enroll runner"))
}

type runnerRequest struct {
	RunnerID uuid.UUID `json:"runner_id"`
	ScopeID  uuid.UUID `json:"scope_id"`
}

// claim is one machine request: the caller names its runner and scope, RequireInTx verifies them.
func (p *plugin) claim(w http.ResponseWriter, r *http.Request) {
	var in runnerRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&in); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	err := p.deps.Tx.WithTx(r.Context(), func(tx pgx.Tx) error {
		_, err := p.deps.Machines.RequireInTx(r.Context(), tx, module.MachineIntent{
			Permission: "rollfix:runner", RunnerID: in.RunnerID, Env: "prod", Protocol: "1",
			Scope: module.ScopeRef{Module: "rollfix", Kind: "group", ID: in.ScopeID},
		})
		return err
	})
	if err != nil {
		if p.deps.Log != nil {
			p.deps.Log.Warn("rollfix claim refused", "err", err)
		}
		w.WriteHeader(http.StatusForbidden)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// enroll is the fixture's only issuance path. The 503 below is a switch of this fixture, not a product feature: the
// script turns it on and off for each server with the file named by ROLLING_ENROLLMENT_GATE.
func (p *plugin) enroll(w http.ResponseWriter, r *http.Request) {
	if _, err := os.Stat(os.Getenv("ROLLING_ENROLLMENT_GATE")); err != nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	var in runnerRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&in); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	var result module.EnrollmentRef
	err := p.deps.Tx.WithTx(r.Context(), func(tx pgx.Tx) error {
		var err error
		result, err = p.deps.Machines.CreateEnrollmentInTx(r.Context(), tx, module.EnrollmentIntent{
			Human: module.HumanIntent{Permission: "rollfix:manage", RequireElevated: true,
				Scope: &module.ScopeRef{Module: "rollfix", Kind: "group", ID: in.ScopeID}},
			RunnerID: in.RunnerID, Env: "prod", Protocol: "1",
		})
		return err
	})
	if err != nil {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(map[string]string{"token": result.Token})
}

// Jobs: rollfix.hold appends "<job id> <pid>" to the file "log" and returns once the file "release" exists, so the
// script decides how long a lease is held and can count the runs of each job.
func (*plugin) Jobs() []module.JobHandler {
	return []module.JobHandler{{Name: "rollfix.hold", Handle: func(ctx context.Context, j module.Job) error {
		var in struct{ Log, Release string }
		raw, err := json.Marshal(j.Payload)
		if err != nil {
			return err
		}
		if err := json.Unmarshal(raw, &in); err != nil {
			return err
		}
		f, err := os.OpenFile(in.Log, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(f, "%s %d\n", j.ID, os.Getpid())
		if closeErr := f.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			return err
		}
		tick := time.NewTicker(100 * time.Millisecond)
		defer tick.Stop()
		for {
			if _, err := os.Stat(in.Release); err == nil {
				return nil
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-tick.C:
			}
		}
	}}}
}
