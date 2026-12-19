//go:build unix

package procctl

import (
	"context"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/knnedy/procstream/internal/collector"
)

// spawn starts a child and returns its key; the child is reaped in the background.
func spawn(t *testing.T, script string) (collector.Key, *exec.Cmd) {
	t.Helper()
	cmd := exec.Command("sh", "-c", script)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill() })
	go cmd.Wait()
	time.Sleep(100 * time.Millisecond) // let sh exec and install its trap
	start, err := collector.Identify(int32(cmd.Process.Pid))
	if err != nil {
		t.Fatal(err)
	}
	return collector.Key{PID: int32(cmd.Process.Pid), Start: start}, cmd
}

func TestTerminateStopsAPoliteProcess(t *testing.T) {
	k, _ := spawn(t, "exec sleep 30")
	res := Terminate(context.Background(), []collector.Key{k}, time.Second)
	if res[0].Outcome != Exited || res[0].Err != nil {
		t.Fatalf("result = %v %v, want exited", res[0].Outcome, res[0].Err)
	}
	if running(k) {
		t.Fatal("still running")
	}
}

func TestTerminateForceKillsAfterGrace(t *testing.T) {
	k, _ := spawn(t, `trap "" TERM; exec sleep 30`) // ignored signals survive exec
	begin := time.Now()
	res := Terminate(context.Background(), []collector.Key{k}, 300*time.Millisecond)
	if res[0].Outcome != Killed {
		t.Fatalf("result = %v %v, want killed", res[0].Outcome, res[0].Err)
	}
	if d := time.Since(begin); d < 300*time.Millisecond {
		t.Fatalf("force-killed after %v, before the grace period", d)
	}
}

func TestStaleKeyIsNeverSignalled(t *testing.T) {
	k, _ := spawn(t, "exec sleep 30")
	stale := collector.Key{PID: k.PID, Start: k.Start - 60_000} // same PID, an older process
	res := Terminate(context.Background(), []collector.Key{stale}, 100*time.Millisecond)
	if res[0].Outcome != Gone {
		t.Fatalf("result = %v, want gone", res[0].Outcome)
	}
	if !running(k) {
		t.Fatal("the process now holding that PID was killed")
	}
}

func TestRefusesGroupAndBroadcastPIDs(t *testing.T) {
	for _, pid := range []int32{0, -1} {
		if err := Signal(collector.Key{PID: pid}, sigTerm); err != collector.ErrExited {
			t.Fatalf("Signal(pid %d) = %v, want refusal", pid, err)
		}
	}
}

func TestPermissionErrorIsClear(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("running as root")
	}
	start, err := collector.Identify(1)
	if err != nil {
		t.Skip("cannot read init")
	}
	err = Signal(collector.Key{PID: 1, Start: start}, 0) // signal 0 only checks permission
	if err != ErrPermission {
		t.Fatalf("signal to init as a normal user = %v, want ErrPermission", err)
	}
}

func TestAssess(t *testing.T) {
	me := int32(os.Getuid())
	cases := []struct {
		name string
		t    Target
		want Risk
	}{
		{"own process", Target{Key: collector.Key{PID: 4242}, PPID: 100, UID: me}, Risk{Root: me == 0}},
		{"root daemon", Target{Key: collector.Key{PID: 800}, PPID: 1, UID: 0}, Risk{Root: true, OtherUser: me != 0}},
		{"init", Target{Key: collector.Key{PID: 1}, UID: 0}, Risk{Root: true, System: true, OtherUser: me != 0}},
		{"kernel thread", Target{Key: collector.Key{PID: 55}, PPID: 2, UID: 0}, Risk{Root: true, System: true, OtherUser: me != 0}},
		{"self", Target{Key: collector.Key{PID: int32(os.Getpid())}, PPID: 100, UID: me}, Risk{Root: me == 0, Self: true}},
	}
	for _, c := range cases {
		if got := Assess(c.t); got != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
	if !Assess(Target{Key: collector.Key{PID: 800}, UID: -1, User: `NT AUTHORITY\SYSTEM`}).System {
		t.Error("Windows SYSTEM account must count as system")
	}
}

func TestSendByName(t *testing.T) {
	k, _ := spawn(t, "trap 'exit 7' USR1; while :; do sleep 0.05; done")
	if err := Send(k, "NOPE"); err != ErrUnsupported {
		t.Fatalf("unknown signal: %v", err)
	}
	if err := Send(k, "USR1"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for running(k) && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if running(k) {
		t.Fatal("USR1 did not reach the trap")
	}
	if err := Send(k, "TERM"); err != collector.ErrExited {
		t.Fatalf("a gone process is never signalled: %v", err)
	}
}

func TestLowerPriorityAndRead(t *testing.T) {
	k, _ := spawn(t, "exec sleep 30")
	if err := SetPriority(k, 10); err != nil {
		t.Fatal(err)
	}
	if n, err := PriorityOf(k); err != nil || n != 10 {
		t.Fatalf("nice = %d %v, want 10", n, err)
	}
	if os.Geteuid() != 0 {
		if err := SetPriority(k, 0); err != ErrRaise {
			t.Fatalf("raising without root: %v, want ErrRaise", err)
		}
	}
}
