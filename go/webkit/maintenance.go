package webkit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/user"

	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/module"
)

const maintenanceUsage = "usage: maintenance on|off|status"

// maintenanceKey is the setting the Maintenance middleware reads (serve.go).
const maintenanceKey = "core.maintenance"

// cliMaintenance implements `maintenance on|off|status` (COR-03): it reads or writes core.maintenance straight in the
// database, so an operator can leave maintenance when nobody can sign in to the API. on/off bump the settings version
// and write a settings.update audit entry in the same transaction, like PATCH /settings (actor system, reason
// "cli: maintenance on|off (os_user=... host=...)"); without an audit sink nothing is changed. The message of the
// setting is kept. Other instances see the change within the settings cache TTL.
func (a *App) cliMaintenance(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New(maintenanceUsage)
	}
	var enable bool
	switch args[0] {
	case "on":
		enable = true
	case "off":
	case "status":
	default:
		return fmt.Errorf("unknown argument %q (%s)", args[0], maintenanceUsage)
	}
	if a.core == nil || a.core.settings == nil {
		return errors.New("maintenance needs the default core components")
	}
	if err := a.Start(ctx, false); err != nil {
		return fmt.Errorf("maintenance: %w", err)
	}
	defer a.Close()
	svc := a.core.settings.Service()
	cur, err := svc.Get(ctx, maintenanceKey)
	if err != nil {
		return fmt.Errorf("maintenance: reading %s: %w", maintenanceKey, err)
	}
	val := map[string]any{}
	if err := json.Unmarshal(cur, &val); err != nil {
		return fmt.Errorf("maintenance: %s is not a JSON object: %w", maintenanceKey, err)
	}
	was, _ := val["enabled"].(bool)
	if args[0] == "status" {
		fmt.Printf("maintenance: %s\n", onOff(was))
		return nil
	}
	if was == enable {
		fmt.Printf("maintenance: already %s\n", onOff(was))
		return nil
	}
	val["enabled"] = enable
	raw, err := json.Marshal(val)
	if err != nil {
		return err
	}
	d := a.Deps()
	if d.Audit == nil { // never change maintenance without an audit record
		return errors.New("maintenance: no audit sink configured; nothing was changed")
	}
	reason := "cli: maintenance " + args[0] + " (" + cliOperator() + ")"
	_, err = svc.Store(ctx, svc.Version(ctx), map[string]json.RawMessage{maintenanceKey: raw}, func(tx pgx.Tx) error {
		return d.Audit.InTx(ctx, tx, module.AuditEntry{Action: "settings.update", TargetType: "settings", Reason: reason,
			Changes: map[string]any{maintenanceKey: map[string]any{"enabled": map[string]any{"old": was, "new": enable}}}})
	})
	if err != nil {
		return fmt.Errorf("maintenance: writing %s: %w", maintenanceKey, err)
	}
	fmt.Printf("maintenance: %s\n", onOff(enable))
	return nil
}

// cliOperator names who ran the command for the audit reason: the OS user and the host ("?" when unknown). The
// audit actor stays system: the CLI has no signed-in user.
func cliOperator() string {
	name := "?"
	if u, err := user.Current(); err == nil && u.Username != "" {
		name = u.Username
	}
	host, err := os.Hostname()
	if err != nil || host == "" {
		host = "?"
	}
	return "os_user=" + name + " host=" + host
}

func onOff(b bool) string {
	if b {
		return "on"
	}
	return "off"
}
