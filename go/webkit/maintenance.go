package webkit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/module"
)

const maintenanceUsage = "usage: maintenance on|off|status"

// maintenanceKey is the setting the Maintenance middleware reads (serve.go).
const maintenanceKey = "core.maintenance"

// cliMaintenance implements `maintenance on|off|status` (COR-03): it reads or writes core.maintenance straight in the
// database, so an operator can leave maintenance when nobody can sign in to the API. on/off bump the settings version
// and write a settings.update audit entry (actor system, reason "cli: maintenance on|off") in the same transaction,
// like PATCH /settings; the message of the setting is kept. Other instances see the change within the settings cache
// TTL.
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
	_, err = svc.Store(ctx, svc.Version(ctx), map[string]json.RawMessage{maintenanceKey: raw}, func(tx pgx.Tx) error {
		if d.Audit == nil {
			return nil
		}
		return d.Audit.InTx(ctx, tx, module.AuditEntry{Action: "settings.update", TargetType: "settings", Reason: "cli: maintenance " + args[0],
			Changes: map[string]any{maintenanceKey: map[string]any{"enabled": map[string]any{"old": was, "new": enable}}}})
	})
	if err != nil {
		return fmt.Errorf("maintenance: writing %s: %w", maintenanceKey, err)
	}
	fmt.Printf("maintenance: %s\n", onOff(enable))
	return nil
}

func onOff(b bool) string {
	if b {
		return "on"
	}
	return "off"
}
