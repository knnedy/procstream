package tui

import (
	"context"
	"os"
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
	me := int32(os.Getuid())
	procs := []collector.Proc{
		{PID: 1, Start: 1, Name: "init", UID: 0, User: "root", RSS: 10 << 20},
		{PID: 300, Start: 3, PPID: 1, Name: "sshd", UID: 0, User: "root", RSS: 8 << 20},
		{PID: 400, Start: 4, PPID: 1, Name: "editor", UID: me, User: "dev", RSS: 300 << 20},
		{PID: 401, Start: 5, PPID: 400, Name: "editor", UID: me, User: "dev", RSS: 100 << 20},
		{PID: int32(os.Getpid()), Start: 6, PPID: 1, Name: "procstream", UID: me, User: "dev", RSS: 20 << 20},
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
	m.tbl.v.me = "dev"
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
	for _, want := range []string{"Kill", "editor · 2 processes", "400 MiB", "SIGTERM, then SIGKILL after 3 s", "y  kill 2", "n  cancel"} {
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
