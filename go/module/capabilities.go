package module

import (
	"slices"
	"strings"
)

// Capability names of the directory SDK (Deps.Capabilities.Has / Require, plan v2 A1): the approved core_read entries
// it needs.
const (
	CapUsersDirectory = "core_read:users_directory" // Users.Search, Users.Page, created_at on Users.Get
	CapUsersPublic    = "core_read:users_public"    // Users.Get / GetMany without created_at
	CapGroupsPublic   = "core_read:groups_public"   // Groups.*
	CapGroupMembers   = "core_read:group_members_public"
)

// Has reports whether c holds the capability named by name: "<field>:<value>" for the list fields of the manifest
// (core_read, events_publish, events_subscribe, jobs, audit_actions, datasets, datasets_read, integrations,
// settings, secrets, permissions, resources, csv_exports, saved_filters, slots, plugin_read, mcp_tools) and the bare
// name for a flag (notify, personal_data, search, storage, human_tx, machine_tx). Where wildcards are allowed, "<prefix>.*" covers
// the values under it. An unknown name is false. Has leaves the manifest, canonical form and approval hash unchanged.
//
// The flags human_tx and machine_tx (Capabilities.HumanTx / MachineTx) are marked Experimental on their fields and may
// change or be removed in a MINOR release (docs/en/guides/public-api.md); Has itself is stable.
func (c Capabilities) Has(name string) bool {
	field, value, ok := strings.Cut(name, ":")
	if !ok {
		switch name {
		case "notify":
			return c.Notify
		case "personal_data":
			return c.PersonalData
		case "search":
			return c.Search
		case "storage":
			return c.Storage != nil
		case "human_tx":
			return c.HumanTx
		case "machine_tx":
			return c.MachineTx
		}
		return false
	}
	var list []string
	switch field {
	case "core_read":
		list = c.CoreRead
	case "events_publish":
		list = c.EventsPublish
	case "events_subscribe":
		list = c.EventsSubscribe
	case "jobs":
		list = c.Jobs
	case "audit_actions":
		list = c.AuditActions
	case "datasets":
		return value != "" && slices.Contains(c.Datasets, value)
	case "integrations":
		return value != "" && slices.Contains(c.Integrations, value)
	case "datasets_read":
		list = c.DatasetsRead
	case "settings":
		list = c.Settings
	case "secrets":
		list = c.Secrets
	case "permissions":
		list = c.Permissions
	case "resources":
		list = c.Resources
	case "csv_exports":
		list = c.CSVExports
	case "saved_filters":
		list = c.SavedFilters
	case "slots":
		list = c.Slots
	case "plugin_read":
		list = c.PluginRead
	case "mcp_tools":
		list = c.MCPTools
	default:
		return false
	}
	return value != "" && MatchCapability(list, value)
}

// CapabilitySet answers what a plugin is approved for right now: Deps.Capabilities (the effective capabilities, the
// manifest narrowed to the approved set, read on every call so an approval or a revocation applies without a restart).
// It only reports: asking changes nothing and grants nothing, the database and the SDK still decide each call. The zero
// value holds nothing (core components and plain modules are not plugins).
type CapabilitySet struct{ has func(string) bool }

// NewCapabilitySet returns a CapabilitySet over has (the app wires the effective capabilities of one plugin).
func NewCapabilitySet(has func(name string) bool) CapabilitySet { return CapabilitySet{has: has} }

// Has reports whether the capability (see Capabilities.Has for the names) is approved now.
func (s CapabilitySet) Has(name string) bool { return s.has != nil && s.has(name) }

// Require returns nil when the capability is approved now, else a *PermissionError (errors.Is ErrPermissionDenied)
// naming it: the same error the Directory SDK returns, so a plugin can check once before it starts a sync.
func (s CapabilitySet) Require(name string) error {
	if s.Has(name) {
		return nil
	}
	return &PermissionError{Permission: name}
}
