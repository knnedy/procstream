// Package procctl signals processes safely: it never signals a process other than the
// one the user saw, and it says which targets need stronger confirmation.
package procctl

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/user"
	"strings"
	"time"

	"github.com/knnedy/procstream/internal/collector"
)

// Target is a process as the user saw it in the list.
type Target struct {
	Key  collector.Key
	PPID int32
	Name string
	UID  int32  // -1 when unknown
	User string // owner name; on Windows the only owner identity
}

// Risk explains why killing a target needs a typed confirmation.
type Risk struct {
	Root      bool // owned by root (Unix)
	System    bool // init, kernel threads, or a Windows system account
	OtherUser bool // owned by someone else
	Self      bool // ProcStream itself
}

// Dangerous reports whether DESIGN.md's typed "yes" confirmation applies.
func (r Risk) Dangerous() bool { return r.Root || r.System || r.OtherUser }

// Assess classifies t for the current user.
func Assess(t Target) Risk {
	r := Risk{Self: int(t.Key.PID) == os.Getpid()}
	if t.Key.PID <= 1 || t.PPID == 2 || t.Key.PID == 2 { // init, kthreadd and kernel threads
		r.System = true
	}
	switch {
	case t.UID == 0:
		r.Root = true
	case isWindowsSystemAccount(t.User):
		r.System = true
	}
	if me, ok := currentOwner(); ok {
		if t.UID >= 0 && me.uid >= 0 {
			r.OtherUser = t.UID != me.uid
		} else if t.User != "" {
			r.OtherUser = !strings.EqualFold(t.User, me.name) && !strings.EqualFold(baseName(t.User), baseName(me.name))
		}
	}
	return r
}

func isWindowsSystemAccount(u string) bool {
	u = strings.ToUpper(u)
	return strings.HasPrefix(u, `NT AUTHORITY\`) || u == "SYSTEM" || strings.HasSuffix(u, `\SYSTEM`)
}

func baseName(u string) string {
	if i := strings.LastIndexByte(u, '\\'); i >= 0 {
		return u[i+1:]
	}
	return u
}

type owner struct {
	uid  int32
	name string
}

func currentOwner() (owner, bool) {
	u, err := user.Current()
	if err != nil {
		return owner{}, false
	}
	o := owner{uid: -1, name: u.Username}
	if n, err := parseUID(u.Uid); err == nil {
		o.uid = n
	}
	return o, true
}

func parseUID(s string) (int32, error) {
	var n int32
	_, err := fmt.Sscanf(s, "%d", &n)
	if err != nil || fmt.Sprint(n) != s { // Windows UIDs are SIDs, not numbers
		return -1, errors.New("not numeric")
	}
	return n, nil
}

// Outcome is what happened to one target.
type Outcome int

const (
	Exited Outcome = iota // stopped after the polite signal
	Killed                // ignored the polite signal and was force-killed
	Gone                  // already exited, or its PID now belongs to another process
	Failed                // see Result.Err
)

func (o Outcome) String() string {
	return [...]string{"exited", "killed", "already gone", "failed"}[o]
}

// Result is the outcome for one target.
type Result struct {
	Key     collector.Key
	Outcome Outcome
	Err     error
}

// ErrPermission means the OS refused; the message says what would work.
var ErrPermission = errors.New("permission denied: the process belongs to another user (run ProcStream with sudo, or as Administrator on Windows)")

// DefaultGrace is how long a process gets to exit cleanly before it is force-killed.
const DefaultGrace = 3 * time.Second

const poll = 50 * time.Millisecond

// Terminate asks each target to exit, then force-kills those still running after grace.
// Windows has no polite signal, so there every target is terminated at once.
func Terminate(ctx context.Context, targets []collector.Key, grace time.Duration) []Result {
	res := make([]Result, len(targets))
	var waiting []int
	for i, k := range targets {
		res[i].Key = k
		err := signal(k, sigTerm)
		switch {
		case errors.Is(err, collector.ErrExited):
			res[i].Outcome = Gone
		case err != nil:
			res[i].Outcome, res[i].Err = Failed, err
		default:
			res[i].Outcome = Exited
			waiting = append(waiting, i)
		}
	}
	waiting = waitExit(ctx, targets, waiting, grace)
	for _, i := range waiting {
		err := signal(targets[i], sigKill)
		switch {
		case errors.Is(err, collector.ErrExited):
			// Exited between the last check and now: the polite signal worked.
		case err != nil:
			res[i].Outcome, res[i].Err = Failed, err
		default:
			res[i].Outcome = Killed
		}
	}
	for _, i := range waitExit(ctx, targets, waiting, time.Second) {
		if res[i].Outcome == Killed {
			res[i].Outcome, res[i].Err = Failed, errors.New("still running after a force kill (stuck in the kernel?)")
		}
	}
	return res
}

// waitExit polls until every waiting target has exited or d passes, returning those left.
func waitExit(ctx context.Context, keys []collector.Key, waiting []int, d time.Duration) []int {
	deadline := time.Now().Add(d)
	for len(waiting) > 0 {
		left := waiting[:0]
		for _, i := range waiting {
			if running(keys[i]) {
				left = append(left, i)
			}
		}
		waiting = left
		if len(waiting) == 0 || time.Now().After(deadline) {
			break
		}
		select {
		case <-ctx.Done():
			return waiting
		case <-time.After(poll):
		}
	}
	return waiting
}

// running reports whether exactly this process (pid and start time) is still alive.
func running(k collector.Key) bool {
	start, err := collector.Identify(k.PID)
	return err == nil && start == k.Start
}

// Tree returns root and every descendant in procs, root first. Children are found by
// PPID, and a child that started before its parent is a reused PID, not a real child.
func Tree(procs []Target, root collector.Key) []collector.Key {
	kids := map[int32][]Target{}
	for _, p := range procs {
		kids[p.PPID] = append(kids[p.PPID], p)
	}
	out := []collector.Key{root}
	seen := map[collector.Key]bool{root: true}
	for i := 0; i < len(out); i++ {
		parent := out[i]
		for _, c := range kids[parent.PID] {
			if seen[c.Key] || c.Key.Start < parent.Start {
				continue
			}
			seen[c.Key] = true
			out = append(out, c.Key)
		}
	}
	return out
}

// SigInfo is a signal the user can pick, with what it does in plain words.
type SigInfo struct {
	Name, Desc string
}

// ErrUnsupported means this OS has no such action.
var ErrUnsupported = errors.New("not supported on this system")

// ErrRaise means only an administrator may raise a process's priority.
var ErrRaise = errors.New("only root can raise priority (lowering works on your own processes)")

// Priority is one choice of scheduling priority: a nice value on Unix, a class on Windows.
type Priority struct {
	Value int
	Label string
}
