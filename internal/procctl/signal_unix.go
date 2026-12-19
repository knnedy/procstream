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

var unixSignals = map[string]syscall.Signal{
	"TERM": syscall.SIGTERM, "INT": syscall.SIGINT, "HUP": syscall.SIGHUP, "QUIT": syscall.SIGQUIT,
	"KILL": syscall.SIGKILL, "STOP": syscall.SIGSTOP, "CONT": syscall.SIGCONT,
	"USR1": syscall.SIGUSR1, "USR2": syscall.SIGUSR2,
}

// Signals lists what Send accepts here, most common first.
func Signals() []SigInfo {
	return []SigInfo{
		{"TERM", "ask it to exit"},
		{"INT", "interrupt, like ctrl+c"},
		{"HUP", "hang up; many daemons reload"},
		{"QUIT", "quit and dump core"},
		{"KILL", "force it to stop now"},
		{"STOP", "pause it"},
		{"CONT", "resume it"},
		{"USR1", "user signal 1 (app-defined)"},
		{"USR2", "user signal 2 (app-defined)"},
	}
}

// Send sends the named signal to exactly the process k names.
func Send(k collector.Key, name string) error {
	s, ok := unixSignals[name]
	if !ok {
		return ErrUnsupported
	}
	return signal(k, s)
}
