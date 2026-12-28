package module

import "errors"

// Integrations gives a plugin the outbound clients of the integration profiles it declares in
// capabilities.integrations (A4, docs/en/guides/plugin-security-rules.md "Integration profiles"). A profile is
// infrastructure configuration (webkit.yaml plugins.integrations.<id>: hosts and ports, allow_private with allowed_cidrs, auth, timeout,
// max_response_mb), owned by the operator and approved separately from the plugin (integration policy approval).
//
// Every request of a client is checked against the effective policy at that moment: the intersection of the approved
// policy and the current configuration. A change that widens the policy (new host or port, allow_private, plain HTTP,
// another credential) stays unused until an administrator approves it; a narrowing applies at once. The credential of
// the profile is added by the transport only to requests whose destination is inside the policy: the plugin never
// reads it, and a redirect outside the policy is refused.
type Integrations interface {
	// Client returns the HTTP client of integration id. It fails with ErrIntegrationNotDeclared when id is not in
	// capabilities.integrations; requests fail (ErrIntegrationUnavailable, wrapped) while the plugin's approval does
	// not cover id or the profile has no approved policy.
	Client(id string) (HTTPClient, error)
}

// ErrIntegrationNotDeclared is returned by Integrations.Client for an id outside capabilities.integrations.
var ErrIntegrationNotDeclared = errors.New("integration not declared in plugin capabilities")

// ErrIntegrationUnavailable is returned (wrapped in *url.Error by the client) for a request to an integration that is
// not configured, whose policy is not approved, or that the plugin's approved capabilities do not cover.
var ErrIntegrationUnavailable = errors.New("integration not configured, not approved or not covered by the plugin approval")
