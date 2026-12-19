package procctl

// niceOf converts the kernel's getpriority result (20 - nice) to a nice value.
func niceOf(raw int) int { return 20 - raw }
