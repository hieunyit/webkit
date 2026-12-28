// Package httpx is the public, module-facing set of strict JSON request/response helpers (SEC-08/SEC-20).
//
// It re-exports the implementation in go/internal/platform/httpx. Router wiring (404/405 fallbacks, feature gates,
// JSON error mapping) stays internal to the framework: see docs/en/guides/public-api.md.
package httpx

import (
	"net/http"

	impl "github.com/hieunyit/webkit/go/internal/platform/httpx"
	"github.com/hieunyit/webkit/go/module"
)

// Request limits enforced by Decode (SEC-20) and ValidateURL (SEC-08).
const (
	MaxBody      = impl.MaxBody
	MaxJSONDepth = impl.MaxJSONDepth
	MaxArrayLen  = impl.MaxArrayLen
	MaxURLLen    = impl.MaxURLLen
)

// Decode reads a strict JSON body into v: 415 on wrong Content-Type, 413 on >1MB, 422 on an unknown field, 400 on
// bad syntax or excessive depth or array length (SEC-20).
func Decode(r *http.Request, v any) error { return impl.Decode(r, v) }

// DecodeOptional is like Decode but accepts an empty body (leaves v untouched).
func DecodeOptional(r *http.Request, v any) error { return impl.DecodeOptional(r, v) }

// DecodeMergePatch decodes a PATCH body (application/merge-patch+json; application/json only on a route without
// module.MergePatch()). On any other method it is Decode: POST/PUT never accept merge-patch+json.
func DecodeMergePatch(r *http.Request, v any) error { return impl.DecodeMergePatch(r, v) }

// JSON writes v with the given status (v nil => no body).
func JSON(w http.ResponseWriter, status int, v any) { impl.JSON(w, status, v) }

// Created writes 201 with a Location header and v as body.
func Created(w http.ResponseWriter, location string, v any) { impl.Created(w, location, v) }

// NoContent writes 204.
func NoContent(w http.ResponseWriter) { impl.NoContent(w) }

// Fail renders err as problem+json.
func Fail(w http.ResponseWriter, r *http.Request, err error) { impl.Fail(w, r, err) }

// RequireActor returns the authenticated Actor of r, or a 401 problem when the request carries none.
func RequireActor(r *http.Request) (module.Actor, error) { return impl.RequireActor(r) }

// ValidateLabels validates label map keys ([a-z0-9_.-]{1,63}) and values (<=255 chars) per spec section 2.
func ValidateLabels(labels map[string]string) error { return impl.ValidateLabels(labels) }

// ValidateURL checks SEC-08: http/https only, max 2048 chars, rejects javascript:/data:.
func ValidateURL(raw string) error { return impl.ValidateURL(raw) }
