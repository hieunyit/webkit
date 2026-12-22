package plugins

import (
	"slices"
	"testing"

	"github.com/hieunyit/webkit/go/module"
)

// Approved mcp_tools survive the intersection (pending_approval); unapproved ones do not.
func TestR4_IntersectCapabilitiesKeepsApprovedMCPTools(t *testing.T) {
	o := IntersectCapabilities(module.Capabilities{MCPTools: []string{"inv.list", "inv.new"}}, module.Capabilities{MCPTools: []string{"inv.list", "inv.gone"}})
	if !slices.Equal(o.MCPTools, []string{"inv.list"}) {
		t.Fatalf("mcp_tools = %v", o.MCPTools)
	}
}
