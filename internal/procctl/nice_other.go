//go:build unix && !linux

package procctl

// niceOf: the C library already returns the nice value here.
func niceOf(raw int) int { return raw }
