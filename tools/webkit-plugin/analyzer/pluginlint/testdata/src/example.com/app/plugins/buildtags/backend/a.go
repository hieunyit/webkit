// Package backend: build-constrained files (P7 re-review: a `//go:build !cgo` file reached the production build
// while check analyzed with cgo on).
package backend // want `nocgo.go: excluded by build constraints`

func A() {}
