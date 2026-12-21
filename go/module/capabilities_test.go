package module

import (
	"errors"
	"testing"
)

// Plan v2 A1: Capabilities.Has names, the CapabilitySet zero value and Require.
func TestA1_CapabilitiesHas(t *testing.T) {
	c := Capabilities{CoreRead: []string{"users_directory", "groups_public"}, Notify: true, Jobs: []string{"sync.*"},
		Datasets: []string{"rep.jobs"}, DatasetsRead: []string{"core.*"}, Integrations: []string{"erp"}, HumanTx: true}
	for cap, want := range map[string]bool{
		CapUsersDirectory: true, CapGroupsPublic: true, CapUsersPublic: false, CapGroupMembers: false,
		"notify": true, "human_tx": true, "search": false, "personal_data": false, "storage": false,
		"jobs:sync.nightly": true, "jobs:other": false, "datasets_read:core.users_by_status": true,
		"datasets:rep.jobs": true, "datasets:core.jobs": false, "datasets_read:rep.jobs": false,
		"integrations:erp": true, "integrations:crm": false, "integrations:": false, "datasets:": false,
		"core_read:": false, "core_read": false, "unknown:x": false, "": false, ":x": false,
	} {
		if got := c.Has(cap); got != want {
			t.Errorf("Has(%q) = %v, want %v", cap, got, want)
		}
	}
	if (Capabilities{}).Has(CapUsersDirectory) {
		t.Error("empty capabilities hold a view")
	}
}

func TestA1_CapabilitySet(t *testing.T) {
	var zero CapabilitySet
	if zero.Has(CapUsersDirectory) {
		t.Error("zero CapabilitySet holds a capability")
	}
	err := zero.Require(CapUsersDirectory)
	var pe *PermissionError
	if !errors.Is(err, ErrPermissionDenied) || !errors.As(err, &pe) || pe.Permission != CapUsersDirectory {
		t.Fatalf("Require on zero value: %v", err)
	}
	on := true
	s := NewCapabilitySet(func(c string) bool { return on && c == CapGroupsPublic })
	if !s.Has(CapGroupsPublic) || s.Require(CapGroupsPublic) != nil || s.Has(CapUsersDirectory) {
		t.Fatal("set answers wrongly")
	}
	on = false // read on every call: a revocation applies at once
	if s.Has(CapGroupsPublic) || !errors.Is(s.Require(CapGroupsPublic), ErrPermissionDenied) {
		t.Fatal("revocation not seen")
	}
}

// Has reads only: the canonical form and the hashes of a manifest do not move.
func TestA1_HasDoesNotChangeHash(t *testing.T) {
	c := Capabilities{CoreRead: []string{"users_public"}}
	before := c.Hash()
	_ = c.Has(CapUsersPublic)
	if c.Hash() != before {
		t.Fatal("Has changed the capabilities hash")
	}
}

func TestCapabilitiesHasExactProviderIDs(t *testing.T) {
	caps := Capabilities{
		Integrations: []string{"*"},
		Datasets:     []string{"report.*"},
		DatasetsRead: []string{"report.*"},
	}
	if caps.Has("integrations:erp") || caps.Has("datasets:report.summary") {
		t.Fatal("only dataset read capabilities support wildcards")
	}
	if !caps.Has("datasets_read:report.summary") {
		t.Fatal("dataset read wildcard is still supported")
	}
}
