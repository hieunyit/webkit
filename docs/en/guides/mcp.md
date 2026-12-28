# Webkit MCP endpoint

For local repository and SDK lookups use [Developer MCP over stdio](../../ai/DEVELOPER-MCP.md). It runs separately and needs no personal token.

Webkit exposes an optional, stateless MCP Streamable HTTP endpoint at `POST /mcp`. It is disabled by default and is
managed from **Admin → System settings → MCP integration**. No MCP or token secrets belong in deployment configuration.

## Enable and connect

1. In Admin → System settings, enable **MCP endpoint** and save. The endpoint URL is `https://<your-webkit-host>/mcp`.
2. As the user who will own the integration, open Personal settings → API tokens and create a named personal token.
3. Select `mcp:connect` and only the business permissions that the MCP client needs. The effective permissions are the
   intersection of the token's selected permissions and the user's current permissions; disabling or revoking the user,
   permission, or token takes effect on subsequent requests. Personal token lifetime remains limited by the normal API
   token policy.
4. Configure the MCP client for Streamable HTTP and set `Authorization: Bearer <personal Webkit API token>`.
   Copy the secret when it is created; Webkit stores only its hash and will not show it again.

The credential is a Webkit personal API token created by a user. It is not an IdP access token, and there is no OAuth
protected-resource discovery endpoint for this custom bearer-token mode. OAuth authorization is optional in MCP; clients
must use the Webkit token described above. See the [MCP authorization specification](https://modelcontextprotocol.io/specification/2026-07-28/basic/authorization).

## Built-in tools and authorization

The core currently exposes `webkit_me`, `webkit_search`, and, when the Dataset service is enabled,
`webkit_dataset_catalog` and `webkit_dataset_query`. Every tool requires `mcp:connect`; dataset permissions and their
existing bounded query rules are applied by the Dataset service. `webkit_search` runs the same search as `GET /search`
(active providers, at most 20 hits). Tool output is capped at 1 MiB.

A token locked to a scope (created with `scope`) connects when the user holds `mcp:connect` at that scope, and never
reaches beyond it: `webkit_search` behaves as `GET /search?scope=<token scope>` (only providers that can restrict their
hits to a scope answer), dataset tools apply the token's scope through the Dataset service, and plugin tools, which are
checked system-wide, are not offered to scope-locked tokens.

A tool that panics returns an error result for that call only; the panic is logged (and counted for the plugin in
`webkit_plugin_panics_total{kind="mcp"}`) and the call is audited as a failure with `panic: true`.

Each tool invocation writes an audit event with the authenticated user, personal credential ID/name/prefix, tool,
required permission, success/failure and duration. Raw token values and tool arguments are never written to the audit log.

Plugins may register read-only tools through `module.Extensions.MCPTools`. Every tool must declare a permission, a strict
object schema with `additionalProperties: false`, an argument validator and a handler. Its name is exposed only while
the plugin gate is active and the current actor has the declared permission. The manifest declares the registered names
under `capabilities.mcp_tools`, which is reviewed and included in the normal capability approval/hash workflow. MCP is
not a generic SQL or arbitrary function execution interface.

## Operational notes

The endpoint rejects cookies, service-account tokens and query-string credentials. Same-origin browser `Origin` values
are accepted; clients without an `Origin` header may connect as native clients. The HTTP transport is stateless and
returns JSON responses; it does not keep MCP sessions in process memory.
