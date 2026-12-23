# ADR: API stability tiers (Stable / Experimental / Test-support)

- **Status: Proposed (2026-12-23)**; owner answers ARC-Q1 and ARC-Q5 are taken from the plan defaults
  (docs/improvement/MASTER_PLAN.md section 6) until confirmed. Becomes Accepted when the owner confirms.
- Date: 2026-12-23. Plan task: ARC-02 (ARC-01 adds the package-level Tier column). Depends on: ADR-release-state.

## Context

`docs/guides/public-api.md` promises SemVer for every exported name of the public Go packages: signatures are never
changed or removed inside a major. PR #89 added `Deps.Machines`, `Machines`, `MachineIntent`, `MachineRef`,
`EnrollmentIntent`, `EnrollmentRef`, `Capabilities.MachineTx`, `MachineOnly`, `TransactionalReplay` and
`RouteSpec.Machine` next to the older `human_tx` surface (`Human`, `HumanIntent`, `Deps.Human`, `Capabilities.HumanTx`)
and `Deps.CoreStats`. All of them are young, have one consumer, and their design is still moving (the machine
credential model, replay handling). With no tier, the first tag would freeze them for the whole 1.x line.

## Decision

Three tiers. The default is `stable`.

| Tier | Meaning |
|---|---|
| `stable` | Every rule of "what is a breaking change" applies (COMPATIBILITY.md). |
| `experimental` | May change or be removed in a MINOR release. Must be recorded under "Experimental" in CHANGELOG. Leaving the tier = a PR that removes the marker plus a DECISIONS entry. |
| `test-support` | SemVer applies to exported functions and types; fakes may gain methods in a MINOR (`testkit`, `testkit/contract`, `module/moduletest`). |

Experimental can be declared at two levels:

- **Symbol:** the doc comment has a line starting `// Experimental:` (like `// Deprecated:`). Symbols are listed under
  "## Experimental" in `docs/guides/public-api.md`. `go/internal/apisurface/experimental_test.go` fails when a marker and
  that list disagree, naming the symbol and the file to fix.
- **Package:** the Tier column of the public package table (ARC-01).

Initial classification (ARC-Q1, ARC-Q5 defaults): `platform/dataset` and `platform/upload` are `stable` (core
consumers exist); `platform/twophase` is `experimental` (one consumer); `module/moduletest` is `test-support`. Initial
experimental symbols: the `human_tx` and `machine_tx` surface and `CoreStats`, as listed in public-api.md.

Narrowing the SemVer promise is only legitimate **before the first tag** (ADR-release-state). After `v1.0.0`, adding a
marker to an already stable symbol is a breaking change.

## Consequences

- Easier: young APIs can be corrected in 1.x without a major bump; the surface snapshot (ARC-03) can tag them `[exp]`.
- Easier: consumers see the tier in the same doc comment `go doc` prints.
- Harder: two lists (Go comments and the docs list) must agree; the test enforces it, at the cost of one bullet per symbol.
- Harder: downstream code using an experimental symbol accepts breakage on MINOR upgrades; CHANGELOG must be read.
- The "Experimental" CHANGELOG section is owned by the Documentation lane (DOCP-07); this PR does not touch CHANGELOG.
