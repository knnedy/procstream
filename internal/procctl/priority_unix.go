//go:build unix

package procctl

import (
	"errors"
	"syscall"

	"github.com/knnedy/procstream/internal/collector"
	"golang.org/x/sys/unix"
)

// Priorities are the nice values offered, lowest priority first.
func Priorities() []Priority {
	return []Priority{
		{19, "19  lowest"}, {15, "15"}, {10, "10  low"}, {5, "5"}, {0, "0  normal"},
		{-5, "−5"}, {-10, "−10  high"}, {-15, "−15"}, {-20, "−20  highest"},
	}
}

// PriorityOf is the process's nice value.
func PriorityOf(k collector.Key) (int, error) {
	if k.PID <= 0 || !running(k) {
		return 0, collector.ErrExited
	}
	raw, err := unix.Getpriority(unix.PRIO_PROCESS, int(k.PID))
	if err != nil {
		return 0, mapErr(err)
	}
	return niceOf(raw), nil
}

// SetPriority sets the nice value of exactly the process k names.
func SetPriority(k collector.Key, nice int) error {
	if k.PID <= 0 || !running(k) {
		return collector.ErrExited
	}
	err := unix.Setpriority(unix.PRIO_PROCESS, int(k.PID), nice)
	if errors.Is(err, syscall.EACCES) {
		return ErrRaise
	}
	return mapErr(err)
}
