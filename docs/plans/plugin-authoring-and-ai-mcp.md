# Plugin authoring and AI MCP direction

This document records the implementation direction for making Webkit easier to extend without weakening the
capability, API-contract, permission, audit, or isolation guarantees.

## Delivery status (2026-12-16)

- **Implemented:** `webkit-plugin new <id> --crud` generates a typed CRUD resource, migration, audited and ETag-checked
  handlers, a localized list page with guarded dialogs, and is validated by CLI tests, plugin ESLint, and workspace
  typecheck. `make plugin-preflight` remains the fast local gate.
- **Implemented:** `--fields <json-file>` adds up to 20 validated string, integer, number, boolean, or enum attributes;
  the generator keeps the field allowlist in OpenAPI, validates values in Go, stores them in plugin-owned JSONB, and
  creates localized forms and detail/list columns. Metadata cannot declare SQL, permissions, or scope behavior.
- **Implemented:** Storybook's `Golden patterns/Enterprise pages` documents list with filters, detail with history,
  hub with a form, and a large dialog with a table.
- **Implemented:** the core MCP endpoint is deployment-configured, disabled by default, stateless, OAuth resource
  audience-bound, permission-checked and audited. See [the operator guide](../en/guides/mcp.md).
- **Implemented (2026-12-17):** the generated CRUD resource uses the platform list contract (keyset pages, `order_by`,
  `q`, status/date and `attrs.<field>` filters) with URL state on the web side, opens a record as `?item=<id>` in an
  edit dialog, and passes gofmt, Spectral, the migration guard and its own contract-checked DB tests as generated
  (CI job `plugin-scaffold`). Field metadata still does not invent tenant-scope rules.

## Plugin creation: progressive paths

The current `webkit-plugin new <id>` is a safe bare skeleton, but its frontend is only a heading and its backend only
lists rows. Keep that path for experienced authors and add a generated CRUD profile:

```sh
webkit-plugin new help_desk --crud
```

The CRUD profile should create one working example resource (`name`, `status`) end to end: OpenAPI list/create/read/
update/delete operations, Postgres migration, Go handlers using `module.Write`, audit actions, If-Match/ETag on edits,
permission declarations, frontend ListPage/FormDialog, vi/en labels, and focused tests. It is a sample to
edit, not a generic runtime form engine. Keep `webkit-plugin sync` as the only way to update generated registries,
API types, workspace membership, capability hash, and lock metadata.

Make the common path forgiving without discarding the production gates:

1. Add `--crud` as a curated profile; do not ask new authors to discover every framework convention before they can
   see a working page.
2. The `--fields <file>` option is implemented for bounded typed attributes (name, type, required, enum values,
   localized label). Searchable/sortable metadata can be added after an explicit API query contract exists. Arbitrary
   SQL, permissions, scope rules, and destructive actions remain explicit code.
3. Add a `webkit-plugin doctor` or `make plugin-preflight` command that runs the fast author feedback checks. Keep
   security, SQL, dependency, license and supply-chain checks in CI; the local preflight is a shorter inner loop, not
   a bypass for CI.
4. Four Storybook examples are implemented in `web/packages/webkit-ui/src/stories/GoldenPatterns.stories.tsx`.
   Add generated-page links to those examples in a follow-up docs pass.

## Lessons to borrow from Gin-Vue-Admin

Borrow the one-command CRUD generation, metadata-driven basic fields/forms, contextual list filters, and visible
system configuration patterns. Keep Webkit's React/shadcn-style primitives, OpenAPI-first clients, server-backed
permissions, keyset pagination, plugin isolation and capability approval. Do not copy Gin-Vue-Admin's Vue/Gin/GORM,
Casbin policy store, dynamic arbitrary routes, or global ORM assumptions into this repository.

## AI MCP belongs at the core boundary, with explicit module contributions

Expose MCP as a core protocol surface and governance layer; modules contribute named tools through a typed contract.
Tool handlers receive the current actor context and call existing module services. They do not receive a database
handle or a general-purpose SQL tool. The core remains responsible for transport, authentication, protocol
validation, rate limiting, response bounds, policy, and audit. A module's tool is invisible unless its plugin is
enabled and the module explicitly registers it.

Initial tools should be read-only and narrowly composed from existing services: current actor identity, search,
dataset catalog, and dataset query. A write tool is a later opt-in: it requires the original business permission,
bounded arguments, a preview/confirmation flow, If-Match where applicable, and an audit entry in the same transaction
as the business write.

### Authentication and protocol baseline

The old `docs/plans/plugin-ai-mcp.md` draft is not an implementation contract. It uses `Mcp-Session-Id` and asks
clients to send Webkit personal API tokens directly. Those choices must be removed before implementation:

- Target the current MCP Streamable HTTP revision (`2026-07-28`): stateless per-request processing; no protocol
  session identifier, GET event stream, or DELETE session endpoint; require and validate the protocol metadata and
  mirrored headers defined by that revision.
- Use OAuth 2.1 access tokens issued for the MCP resource (audience bound); do not pass through a Webkit API token or
  accept a token minted for another API. The configured authorization server must publish protected-resource
  metadata and support PKCE/resource indicators. The MCP request is mapped to a Webkit actor, then every tool checks
  Webkit permissions and scope under that actor.
- Validate `Origin` where present, reject untrusted browser origins, enforce JSON-RPC and content negotiation limits,
  cap request and response sizes, and redact secret-shaped values from audit and tool output.
- Tool listing is permission-filtered. Hiding a tool is only presentation; `tools/call` repeats authorization at
  execution time. Tool schemas use strict allowlists and reject unknown input fields.

Before coding authentication, verify how the configured OIDC deployment can issue audience-bound OAuth access tokens
for Webkit MCP. Webkit currently acts as an OIDC relying party for SSO; that alone does not make it an OAuth
authorization server. If the deployment IdP is the MCP authorization server, the resource metadata and actor mapping
must be explicit. Otherwise implement the required authorization-server surface instead of treating personal API
tokens as OAuth tokens.

### Delivery order

1. Correct this design against the live protocol and deployment OIDC configuration.
2. Add the typed module tool contribution contract and core stateless MCP transport, initially with no write tools.
3. Add audience-validated OAuth resource authentication and actor mapping before enabling the endpoint.
4. Add read-only built-ins and security/interop tests using a protocol Inspector or official SDK.
5. Add administration UI/policies only when a concrete operations workflow requires them.
6. Add write tools individually, each with a reviewable preview/confirmation contract and end-to-end authorization
   tests.
