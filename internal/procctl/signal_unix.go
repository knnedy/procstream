//go:build unix

package procctl

import (
	"errors"
	"syscall"

	"github.com/knnedy/procstream/internal/collector"
)

const (
	sigTerm = syscall.SIGTERM
	sigKill = syscall.SIGKILL
)

// Signal sends sig to exactly the process k names, or returns ErrExited if it is gone.
func Signal(k collector.Key, sig syscall.Signal) error { return signal(k, sig) }

func signal(k collector.Key, sig syscall.Signal) error {
	if k.PID <= 0 { // kill(0) and kill(-1) would signal whole groups or everything we own
		return collector.ErrExited
	}
	if done, err := pinnedSignal(k, sig); done {
		return err
	}
	if !running(k) {
		return collector.ErrExited
	}
	return mapErr(syscall.Kill(int(k.PID), sig))
}

func mapErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, syscall.ESRCH):
		return collector.ErrExited
	case errors.Is(err, syscall.EPERM):
		return ErrPermission
	}
	return err
}
