package procctl

import (
	"errors"
	"syscall"

	"github.com/knnedy/procstream/internal/collector"
	"golang.org/x/sys/unix"
)

// pinnedSignal opens a pidfd first, so a reused PID can't be hit between the identity
// check and the signal. done is false on kernels older than 5.3.
func pinnedSignal(k collector.Key, sig syscall.Signal) (done bool, err error) {
	fd, err := unix.PidfdOpen(int(k.PID), 0)
	if errors.Is(err, unix.ESRCH) {
		return true, collector.ErrExited
	}
	if err != nil {
		return false, nil
	}
	defer unix.Close(fd)
	if !running(k) {
		return true, collector.ErrExited
	}
	return true, mapErr(unix.PidfdSendSignal(fd, sig, nil, 0))
}
