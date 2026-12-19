package tui

import (
	"context"
	"os"
	"os/user"
	"runtime"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/knnedy/procstream/internal/collector"
	"github.com/knnedy/procstream/internal/engine"
	"github.com/knnedy/procstream/internal/metric"
	"github.com/knnedy/procstream/internal/procctl"
)

// killModel lists the user's own editor (two processes), a root daemon, init and
// ProcStream itself. Its terminate records what it was asked to kill and signals nothing.
func killModel(t *testing.T) (*Model, *[]collector.Key) {
	t.Helper()
	me, who := int32(os.Getuid()), "dev"
	if runtime.GOOS == "windows" { // no numeric uid: the owner is the account name
		u, err := user.Current()
		if err != nil {
			t.Skip(err)
		}
		who = u.Username
	}
	procs := []collector.Proc{
		{PID: 1, Start: 1, Name: "init", UID: 0, User: "root", RSS: 10 << 20},
		{PID: 300, Start: 3, PPID: 1, Name: "sshd", UID: 0, User: "root", RSS: 8 << 20},
		{PID: 400, Start: 4, PPID: 1, Name: "editor", UID: me, User: who, RSS: 300 << 20},
		{PID: 401, Start: 5, PPID: 400, Name: "editor", UID: me, User: who, RSS: 100 << 20},
		{PID: int32(os.Getpid()), Start: 6, PPID: 1, Name: "procstream", UID: me, User: who, RSS: 20 << 20},
	}
	var frames []collector.Frame
	for s := range 3 {
		frames = append(frames, collector.Frame{Procs: procs, System: collector.System{At: t0.Add(time.Duration(s) * time.Second),
			MemTotal: metric.Of(16 << 30), Cores: make([]collector.CPUTimes, 2)}})
	}
	var clock time.Time
	eng := engine.New(&collector.Fake{Frames: frames}, engine.Config{Now: func() time.Time { return clock }})
	for _, fr := range frames {
		clock = fr.System.At
		eng.SampleSystem(context.Background())
		eng.SampleProcs(context.Background())
	}
	m := New(eng, collector.Static{Hostname: "box", Cores: 2}, nil, testModel().th, Options{})
	var killed []collector.Key
	m.terminate = func(_ context.Context, keys []collector.Key, _ time.Duration) []procctl.Result {
		killed = append(killed, keys...)
		out := make([]procctl.Result, len(keys))
		for i, k := range keys {
			out[i] = procctl.Result{Key: k, Outcome: procctl.Exited}
		}
		return out
	}
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 48})
	m.tbl.v.me = who
	content(m)
	return m, &killed
}

func selectName(t *testing.T, m *Model, name string) {
	t.Helper()
	for _, r := range m.tbl.rows {
		if r.name == name {
			m.tbl.sel, m.tbl.picked = r.id, true
			return
		}
	}
	t.Fatalf("no row %q", name)
}

// run feeds a command's message back, as Bubble Tea would.
func run(m *Model, cmd tea.Cmd) {
	if cmd != nil {
		m.Update(cmd())
	}
}

func TestKillAGroupAsksThenKillsEveryMember(t *testing.T) {
	m, killed := killModel(t)
	selectName(t, m, "editor")
	press(m, "x")
	out := content(m)
	for _, want := range []string{"Kill", "editor · 2 processes", "400 MiB", killPlan(), "y  kill 2", "n  cancel"} {
		if !strings.Contains(out, want) {
			t.Errorf("confirmation lacks %q", want)
		}
	}
	if len(*killed) != 0 {
		t.Fatal("nothing is killed before y")
	}
	run(m, m.onKey(tea.KeyPressMsg{Code: 'y', Text: "y"}))
	if len(*killed) != 2 || m.kill != nil {
		t.Fatalf("y kills both members: %v", *killed)
	}
	if !strings.Contains(content(m), "editor · 2 processes: 2 exited") {
		t.Fatal("the outcome is reported")
	}
}

// killPlan is how the confirmation says it will stop them, which differs on Windows.
func killPlan() string {
	if runtime.GOOS == "windows" {
		return "Ends them at once"
	}
	return "SIGTERM, then SIGKILL after 3 s"
}

func TestKillingRootNeedsATypedYes(t *testing.T) {
	m, killed := killModel(t)
	selectName(t, m, "sshd")
	press(m, "x", "y")
	if len(*killed) != 0 || m.kill == nil {
		t.Fatal("y alone does not kill a root process")
	}
	if !strings.Contains(content(m), "Owned by root (1): type yes to kill.") {
		t.Fatal("it says whose process it is and what to type")
	}
	press(m, "backspace", "y", "e", "s")
	run(m, m.onKey(tea.KeyPressMsg{Code: tea.KeyEnter}))
	if len(*killed) != 1 || (*killed)[0].PID != 300 {
		t.Fatalf("typed yes then enter kills it: %v", *killed)
	}
}

func TestInitAndProcStreamAreNeverKilled(t *testing.T) {
	m, killed := killModel(t)
	for _, name := range []string{"init", "procstream"} {
		selectName(t, m, name)
		press(m, "x")
		if !strings.Contains(content(m), "Nothing to kill") {
			t.Fatalf("%s: the confirmation refuses", name)
		}
		press(m, "y", "enter", "esc")
	}
	if len(*killed) != 0 {
		t.Fatalf("killed %v", *killed)
	}
}

func TestTaggedProcessesAreKilledTogether(t *testing.T) {
	m, killed := killModel(t)
	selectName(t, m, "editor") // a group: both its processes
	press(m, "space")
	selectName(t, m, "procstream")
	press(m, "space")
	if out := content(m); !strings.Contains(out, "3 tagged") {
		t.Fatal("the list says how many are tagged")
	}
	press(m, "x")
	out := content(m)
	if !strings.Contains(out, "Skips 1 process: ProcStream itself") || !strings.Contains(out, "y  kill 2") || !strings.Contains(out, "editor") {
		t.Fatalf("tagged kill lists them and skips ProcStream:\n%s", out)
	}
	run(m, m.onKey(tea.KeyPressMsg{Code: 'y', Text: "y"}))
	if len(*killed) != 2 || len(m.tags) != 0 {
		t.Fatalf("killed %v, tags left %d", *killed, len(m.tags))
	}
}

// fakeActs records what signal and renice did; the targets' nice starts at 0.
type fakeActs struct {
	sent map[collector.Key]string
	nice map[collector.Key]int
}

func useFakeActs(m *Model) *fakeActs {
	f := &fakeActs{sent: map[collector.Key]string{}, nice: map[collector.Key]int{}}
	m.acts.send = func(k collector.Key, name string) error { f.sent[k] = name; return nil }
	m.acts.setPriority = func(k collector.Key, v int) error {
		if v < f.nice[k] {
			return procctl.ErrRaise
		}
		f.nice[k] = v
		return nil
	}
	m.acts.priorityOf = func(k collector.Key) (int, error) { return f.nice[k], nil }
	m.acts.priorities = func() []procctl.Priority { // nice levels, as Unix offers them
		return []procctl.Priority{{Value: 19, Label: "19  lowest"}, {Value: 10, Label: "10  low"}, {Value: 5, Label: "5"}, {Value: 0, Label: "0  normal"}, {Value: -10, Label: "−10  high"}}
	}
	return f
}

func TestSignalPicksFromAListAndSendsToEveryMember(t *testing.T) {
	m, _ := killModel(t)
	f := useFakeActs(m)
	m.acts.signals = func() []procctl.SigInfo {
		return []procctl.SigInfo{{Name: "TERM", Desc: "ask it to exit"}, {Name: "HUP", Desc: "hang up"}}
	}
	selectName(t, m, "editor")
	press(m, "K")
	if out := content(m); !strings.Contains(out, "Signal") || !strings.Contains(out, "hang up") || !strings.Contains(out, "send TERM to 2") {
		t.Fatal("the signal list shows each signal with what it does")
	}
	press(m, "j")
	run(m, m.onKey(tea.KeyPressMsg{Code: tea.KeyEnter}))
	if len(f.sent) != 2 || f.sent[collector.Key{PID: 400, Start: 4}] != "HUP" {
		t.Fatalf("sent %v", f.sent)
	}
	if !strings.Contains(content(m), "sent HUP to editor · 2 processes") {
		t.Fatal("the outcome is reported")
	}
}

func TestReniceMarksTheCurrentLevelAndReportsFailures(t *testing.T) {
	m, _ := killModel(t)
	f := useFakeActs(m)
	f.nice[collector.Key{PID: 400, Start: 4}], f.nice[collector.Key{PID: 401, Start: 5}] = 10, 10
	selectName(t, m, "editor")
	press(m, "r")
	if a := m.action; a == nil || a.choices[a.now].value != 10 || a.cur != a.now {
		t.Fatal("renice starts on the current level, marked now")
	}
	press(m, "j", "j") // down the list is higher priority: 10, 5, 0
	run(m, m.onKey(tea.KeyPressMsg{Code: tea.KeyEnter}))
	if out := content(m); !strings.Contains(out, "2 of 2 failed (only root can raise priority") {
		t.Fatalf("raising without root says why:\n%s", out)
	}
}

func TestSignallingRootNeedsATypedYes(t *testing.T) {
	m, _ := killModel(t)
	f := useFakeActs(m)
	selectName(t, m, "sshd")
	press(m, "K", "enter")
	if len(f.sent) != 0 || m.action == nil || !m.action.typing {
		t.Fatal("enter on a root process asks for yes first")
	}
	press(m, "y", "e", "s")
	run(m, m.onKey(tea.KeyPressMsg{Code: tea.KeyEnter}))
	if len(f.sent) != 1 {
		t.Fatalf("sent %v", f.sent)
	}
}
