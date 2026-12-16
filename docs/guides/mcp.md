# Webkit MCP endpoint

Webkit exposes an optional, stateless MCP Streamable HTTP endpoint at `POST /mcp`. It is disabled by default and
configured by the deployment; there is no browser setting or API-token fallback. The endpoint accepts OAuth access
tokens signed with RS256 and checks issuer, exact resource audience, expiry, `mcp:tools` scope, and a configured claim
containing the UUID of an active Webkit user. Every call then runs as that user's normal Webkit actor and authorization
context.

## Deployment configuration

Set these keys in the deployment's Webkit config (Helm `config` values are mounted as `webkit.yaml`):

```yaml
mcp:
  enabled: true
  issuer: https://identity.example.com/
  authorization_server: https://identity.example.com/
  jwks_url: https://identity.example.com/.well-known/jwks.json
  resource_uri: https://portal.example.com/mcp
  audience: https://portal.example.com/mcp
  user_id_claim: webkit_user_id
```

All URLs must be absolute HTTPS URLs. `audience` must exactly equal `resource_uri`; MCP will fail closed during startup
if the configuration is incomplete or inconsistent. `authorization_server` defaults to `issuer`. Local development
also needs HTTPS endpoints for the MCP issuer and JWKS; MCP does not relax transport checks for loopback. Keep this endpoint disabled until the identity provider is
configured to issue an RS256-signed access token for the MCP resource, with the configured issuer and audience, a
`mcp:tools` scope, and `webkit_user_id` (or the configured claim) set to the Webkit user's UUID. The token's `kid` must
identify a signing key in the HTTPS JWKS document. The provider must use OAuth resource indicators so the token is
audience-bound to this MCP server.

Webkit serves the RFC 9728 protected-resource metadata document at
`/.well-known/oauth-protected-resource/mcp`. MCP clients should discover it and obtain a resource-specific token from
the configured authorization server. Personal `wk_` tokens, cookies, query-string tokens, tokens for another
audience, and tokens without the MCP scope are rejected. Only same-origin browser `Origin` values are accepted; clients
without an `Origin` header may connect as native clients.

## Built-in tools and authorization

The core currently exposes `webkit_me`, `webkit_search`, and, when the Dataset service is enabled,
`webkit_dataset_catalog` and `webkit_dataset_query`. Dataset permissions and their existing bounded query rules are
applied by the Dataset service. Search is limited to active providers and a small result count. Tool output is capped at
1 MiB. Each tool call writes an audit record containing the tool name and outcome, but not its arguments.

Plugins may register read-only tools through `module.Extensions.MCPTools`. Every tool must declare a permission, a strict
object schema with `additionalProperties: false`, an argument validator and a handler. Its name is exposed only while
the plugin gate is active and the current actor has the declared permission. The manifest declares the registered names
under `capabilities.mcp_tools`, which is reviewed and included in the normal capability approval/hash workflow. MCP is
not a generic SQL or arbitrary function execution interface.

## Operational notes

- Rotate signing keys by publishing overlapping JWKS keys and keep each JWT `kid` unique during the overlap.
- Keep the resource URL stable; changing it requires matching changes to both `mcp.audience` and the authorization
  server's resource registration.
- Test the deployed authorization server's token claims and discovery from an MCP client before enabling it in
  production. Unsupported issuers, algorithms, scopes, or user claims fail closed.
- The HTTP transport is stateless and returns JSON responses; it does not keep MCP sessions in process memory.
