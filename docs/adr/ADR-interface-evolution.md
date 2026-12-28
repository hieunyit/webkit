# ADR: evolving public interfaces (framework-implemented vs user-implemented)

- **Status: Accepted 2026-12-23 by the maintainer** (plan defaults ARC-Q4 kept).
- Date: 2026-12-23. Plan task: ARC-05. Depends on: ADR-api-stability-tiers, the public package list (ARC-01).

## Context

`docs/vi/guides/public-api.md` promises that public packages only grow inside a major. For an interface that is not
enough: adding a method is harmless to code that *calls* it and breaks code that *implements* it. `Router.Batch` was
added to `module.Router` this way (DECISIONS) and any downstream implementation of `Router` stopped compiling. Without
a rule, neither a reviewer nor a signature gate (ARC-03) can tell the two cases apart.

## Decision

Every exported interface of a public package has exactly one kind, recorded in
`go/internal/apisurface/kinds_test.go`. `TestARC05_EveryPublicInterfaceHasAKind` fails on an unclassified or stale
entry.

| Kind | Who implements it | Adding a method in 1.x |
|---|---|---|
| `impl:framework` | The framework only, plus its fakes in `module/moduletest` and `testkit` (updated in the same PR). Examples: `Router`, `Authz`, `Audit`, `UserReader`, `Jobs`, `Events`, `Storage`, `Human`, `Machines`. | Additive (MINOR). |
| `impl:user` | Downstream modules, plugins or apps. Examples: `Module`, `Plugin`, `DatasetProvider`, `SearchProvider`, `idempotency.Store`. | **Never.** |

- Downstream code must not implement an `impl:framework` interface, except through the fakes above or by embedding the
  interface in its own type (a wrapper that keeps compiling when methods are added).
- To extend an `impl:user` interface, add a named **optional interface** and type-assert it in one place (existing
  examples: `module.Runner`, `module.ScopeBatchGetter`, `module.ImportKindV2`). Add a helper such as
  `module.GetScopes` or `module.AsX(v) (X, bool)` when the assertion is needed in several places.
- Structs only gain fields, and the zero value of a new field must keep the old behaviour.
- Functions never change parameters; add a `FooWith(opts)` variant or a functional option.
- When unsure, classify as `impl:user`. Moving from `impl:user` to `impl:framework` narrows a promise and needs the
  major-version rules; the opposite direction is always allowed.

How `Router.Batch` should have been done (illustration only, `Router` is not changed): a `BatchRouter` interface with
the `Batch` method, type-asserted where bulk routes are registered. `Router` is `impl:framework` today, so a new method
on it is allowed by this policy.

## Consequences

- Easier: services in `module.Deps` can grow without a major bump; the surface gate (ARC-03) can decide mechanically.
- Harder: an `impl:user` interface grows only through optional interfaces, which are less discoverable.
- Harder: a downstream test double that implements a framework interface by hand (for one without a `moduletest` fake,
  e.g. `Storage` or `SecretReader`) can break on a MINOR upgrade. Embedding the interface avoids that.
- Every new exported interface costs one line in `kinds_test.go`.
