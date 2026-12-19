//go:build unix && !linux

package procctl

import (
	"syscall"

	"github.com/knnedy/procstream/internal/collector"
)

// pinnedSignal has no pidfd here; callers fall back to check-then-kill.
func pinnedSignal(collector.Key, syscall.Signal) (bool, error) { return false, nil }
