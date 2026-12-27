# `go/module`: plugins and the manifest

A plugin is a `Module` with a manifest:

```go
type Plugin interface {
	Module
	Manifest() []byte // raw plugin.yaml, go:embed
}
```

Register it with `App.UsePlugin`. The core gates routes, jobs, events and extensions by state (`enabled`, `disabled`, `failed`, `tripped`, `missing`, `pending_approval`). At startup, everything the plugin registers must be in `capabilities`, or the plugin becomes `failed`. Guides: [plugins](../../guides/plugins.md), [plugin-isolation](../../guides/plugin-isolation.md). Source: [plugin.go](../../../../go/module/plugin.go). Sample: [inventory's plugin.yaml](../../../../plugins/inventory/plugin.yaml).

## Parsing and checking a manifest

```go
func ParseManifest(raw []byte) (*PluginManifest, error)
```

Parses strictly (an unknown key is an error), fills the defaults (`routes` = `["/<id>"]`, `constructor` = `New`, `frontend.entry` = `frontend/index.ts`), then calls `Validate`.

```go
m, err := module.ParseManifest(raw)
// m.Capabilities.Routes == [/notes], m.EffectiveIsolation() == "isolated", m.EffectiveTier() == "standard"
```

## Main rules

- `id` must not equal a core name (`IsReservedPluginName`) and must not end in `_api`. `name` needs both `vi` and `en`. `version` is a semver.
- `capabilities.permissions` start with `<id>:` or a declared resource; `audit_actions`, `events_publish`, `jobs` and `settings` start with `<id>.` or a declared resource.
- `public_routes` need a `reason`. `egress.host` is a DNS name, not an IP. `secrets` start with `WEBKIT_PLUGIN_<ID>_`.
- `isolation`: `isolated` (default, own role and pool), `trusted` (the core role; requires `approval_mode: git`), `remote` (does not run in this version).
- `tier`: `light`, `standard` (default), `heavy`. `limits` above the core ceiling are cut to the ceiling.
- `ApprovalHash()` hashes the capabilities and the security-relevant fields (including `dependencies`). Changing them makes the plugin wait for approval again.

## Asking about capabilities

```go
func (c Capabilities) Has(name string) bool            // "permissions:note:read", "notify"
func (c Capabilities) AllowsRoute(path string) bool
func MatchCapability(patterns []string, value string) bool // exact, "*", or a prefix "a.*" / "a:*"
```

`ParseSemverRange(s)` reads `webkit_compat`; `SemverRange.Contains(v)` treats a version it cannot parse (such as `dev`) as a match. `Capabilities.Hash()` and `Canonical()` are used for approval.
