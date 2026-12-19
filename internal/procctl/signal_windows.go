//go:build windows

package procctl

import (
	"errors"

	"github.com/knnedy/procstream/internal/collector"
	"golang.org/x/sys/windows"
)

type sig int

const (
	sigTerm sig = iota
	sigKill
)

// signal terminates the process; Windows has no polite signal for arbitrary processes.
func signal(k collector.Key, _ sig) error {
	if k.PID <= 0 {
		return collector.ErrExited
	}
	// Holding the handle pins the process object, so the identity check stays valid.
	h, err := windows.OpenProcess(windows.PROCESS_TERMINATE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(k.PID))
	if err != nil {
		if errors.Is(err, windows.ERROR_ACCESS_DENIED) {
			return ErrPermission
		}
		return collector.ErrExited
	}
	defer windows.CloseHandle(h)
	if !running(k) {
		return collector.ErrExited
	}
	if err := windows.TerminateProcess(h, 1); err != nil {
		if errors.Is(err, windows.ERROR_ACCESS_DENIED) {
			return ErrPermission
		}
		return err
	}
	return nil
}

// Signals lists what Send accepts here: Windows can only end a process.
func Signals() []SigInfo {
	return []SigInfo{{"KILL", "end the process now (Windows has no other signals)"}}
}

// Send ends the process k names; Windows has no other signals.
func Send(k collector.Key, name string) error {
	if name != "KILL" {
		return ErrUnsupported
	}
	return signal(k, sigKill)
}
