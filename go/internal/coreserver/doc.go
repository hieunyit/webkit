// Package coreserver holds the server-side types generated from api/core.openapi.yaml with oapi-codegen v2.9.0
// (PLT-07/A01, spec 10.1 "oapi-codegen (strict server) cho Go"): the models, the chi ServerInterface and the
// StrictServerInterface with one typed request/response object per operation.
//
// The core handlers are deliberately NOT wired through these interfaces (DECISIONS N3): the spec stays the source of
// truth through runtime request validation (internal/platform/reqvalidate), the route conformance test
// (testkit.CheckXPermission + TestRBAC07, which also checks that every operation of this interface is served) and
// response validation in tests (testkit/contract). Regenerate with `make gen-api`; CI fails when the file is stale.
package coreserver

//go:generate sh gen.sh
