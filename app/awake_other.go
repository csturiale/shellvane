//go:build !windows && !(darwin && cgo)

package app

// keepAwake: nothing to do here (Linux desktops have no common API).
func keepAwake(bool) {}
