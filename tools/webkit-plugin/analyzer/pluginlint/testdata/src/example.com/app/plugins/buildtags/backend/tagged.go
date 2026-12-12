//go:build linux || !linux

package backend // want `build constraints are not allowed in plugins`

func B() {}
