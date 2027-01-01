package webkit

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/hieunyit/webkit/go/platform/db"
)

// budgetReport is the JSON form of `budget --json`.
type budgetReport struct {
	Replicas    int            `json:"replicas"`
	CorePool    int            `json:"core_pool"`
	Listen      int            `json:"listen"`
	PrivacyPool int            `json:"privacy_pool"`
	PluginPools map[string]int `json:"plugin_pools"`
	Reserved    int            `json:"reserved"`
	PerPod      int            `json:"per_pod"`
	Total       int            `json:"total"`
	ServerLimit *int           `json:"server_limit,omitempty"` // omitted with --offline
	RoleTotal   int            `json:"role_total"`
	RoleLimit   *int           `json:"role_limit,omitempty"` // omitted with --offline or without CONNECTION LIMIT
	Ratio       *float64       `json:"ratio,omitempty"`
	Result      string         `json:"result"` // ok, warn, exceeded, unknown (offline)
	Message     string         `json:"message,omitempty"`
}

// cliBudget prints the Postgres connection plan that `serve` checks at start (checkConnBudget), so an operator can
// size max_connections before a deploy. With --offline it reads no server limits and only prints the plan. Exit
// status: 0 within budget (a warning above 80% is printed), error when the plan exceeds the limits and
// db.allow_overcommit is off.
func (a *App) cliBudget(ctx context.Context, args []string) error {
	return a.budgetTo(ctx, args, os.Stdout)
}

func (a *App) budgetTo(ctx context.Context, args []string, out io.Writer) error {
	fs := flag.NewFlagSet("budget", flag.ContinueOnError)
	offline := fs.Bool("offline", false, "do not connect: print the plan without the server limits")
	asJSON := fs.Bool("json", false, "print one JSON object")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if !*offline && a.pool == nil {
		pool, err := db.ConnectWithOptions(ctx, a.cfg.DB.URL, a.dbOptions())
		if err != nil {
			return fmt.Errorf("db: %w (use --offline to print the plan without the server limits)", err)
		}
		a.pool = pool
		defer func() { pool.Close(); a.pool = nil }()
	}
	b, err := a.connBudget(ctx)
	if err != nil {
		return fmt.Errorf("db connection budget: cannot read server limits: %w", err)
	}
	if *offline {
		b.ServerLimit, b.RoleLimit = 0, -1
	}
	rep := budgetReport{Replicas: b.Replicas, CorePool: b.CorePool, Listen: b.Listen, PrivacyPool: b.PrivacyPool,
		PluginPools: b.PluginPools, Reserved: b.Reserved, PerPod: b.PerPod(), Total: b.Total(), RoleTotal: b.RoleTotal(),
		Result: "unknown"}
	var checkErr error
	if !*offline {
		sl, rl, r := b.ServerLimit, b.RoleLimit, b.Ratio()
		rep.ServerLimit, rep.Ratio = &sl, &r
		if rl >= 0 {
			rep.RoleLimit = &rl
		}
		warn, err := b.Check(a.cfg.DB.AllowOvercommit)
		switch {
		case err != nil:
			rep.Result, rep.Message, checkErr = "exceeded", err.Error(), err
		case warn != "":
			rep.Result, rep.Message = "warn", warn
		default:
			rep.Result = "ok"
		}
	}
	if *asJSON {
		enc := json.NewEncoder(out)
		if err := enc.Encode(rep); err != nil {
			return err
		}
		return checkErr
	}
	line := b.String()
	if *offline { // no server limits: drop the "of 0 usable server connections" comparison
		line = strings.TrimSuffix(line, fmt.Sprintf(" = %d of 0 usable server connections", b.Total()))
	}
	text := line + "\n"
	switch rep.Result {
	case "unknown":
		text += fmt.Sprintf("planned %d connections (%d per pod); server limits not read (--offline)\n", rep.Total, rep.PerPod)
	case "ok":
		text += fmt.Sprintf("ok: %.0f%% of the limit\n", 100**rep.Ratio)
	case "warn":
		text += "warning: " + rep.Message + "\n"
	}
	if _, err := io.WriteString(out, text); err != nil {
		return err
	}
	return checkErr
}
