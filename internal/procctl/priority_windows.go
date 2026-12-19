//go:build windows

package procctl

import (
	"errors"

	"github.com/knnedy/procstream/internal/collector"
	"golang.org/x/sys/windows"
)

// Windows priority classes, lowest first; realtime is left out on purpose.
var classes = []uint32{
	windows.IDLE_PRIORITY_CLASS, windows.BELOW_NORMAL_PRIORITY_CLASS, windows.NORMAL_PRIORITY_CLASS,
	windows.ABOVE_NORMAL_PRIORITY_CLASS, windows.HIGH_PRIORITY_CLASS,
}

// Priorities are the classes offered, lowest first.
func Priorities() []Priority {
	return []Priority{{0, "idle"}, {1, "below normal"}, {2, "normal"}, {3, "above normal"}, {4, "high"}}
}

func open(k collector.Key, access uint32) (windows.Handle, error) {
	if k.PID <= 0 {
		return 0, collector.ErrExited
	}
	h, err := windows.OpenProcess(access|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(k.PID))
	if err != nil {
		if errors.Is(err, windows.ERROR_ACCESS_DENIED) {
			return 0, ErrPermission
		}
		return 0, collector.ErrExited
	}
	if !running(k) { // the handle pins the process, so this check stays true
		windows.CloseHandle(h)
		return 0, collector.ErrExited
	}
	return h, nil
}

// PriorityOf is the index of the process's class in Priorities.
func PriorityOf(k collector.Key) (int, error) {
	h, err := open(k, 0)
	if err != nil {
		return 0, err
	}
	defer windows.CloseHandle(h)
	c, err := windows.GetPriorityClass(h)
	if err != nil {
		return 0, err
	}
	for i, cl := range classes {
		if cl == c {
			return i, nil
		}
	}
	return 0, ErrUnsupported // realtime: not one we offer
}

// SetPriority sets the class at index v of Priorities.
func SetPriority(k collector.Key, v int) error {
	if v < 0 || v >= len(classes) {
		return ErrUnsupported
	}
	h, err := open(k, windows.PROCESS_SET_INFORMATION)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	if err := windows.SetPriorityClass(h, classes[v]); err != nil {
		if errors.Is(err, windows.ERROR_ACCESS_DENIED) {
			return ErrPermission
		}
		return err
	}
	return nil
}
