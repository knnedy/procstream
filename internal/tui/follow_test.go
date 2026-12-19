package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/knnedy/procstream/internal/collector"
	"github.com/knnedy/procstream/internal/engine"
	"github.com/knnedy/procstream/internal/metric"
)

// followModel: "busy" outranks "worker"; worker (the one followed) exits at frame 8.
// step(n) samples n more frames.
func followModel(t *testing.T) (*Model, func(n int)) {
	t.Helper()
	var frames []collector.Frame
	for s := range 12 {
		procs := []collector.Proc{{PID: 10, Start: 1, Name: "busy", User: "dev", RSS: 50 << 20, CPUTime: float64(s) * 1.5}}
		if s < 8 {
			procs = append(procs, collector.Proc{PID: 20, Start: 2, Name: "worker", User: "dev", RSS: 700 << 20, CPUTime: float64(s) * 0.2})
		}
		frames = append(frames, collector.Frame{Procs: procs, System: collector.System{At: t0.Add(time.Duration(s) * time.Second),
			MemTotal: metric.Of(16 << 30), Cores: make([]collector.CPUTimes, 2), CPU: collector.CPUTimes{Busy: float64(s), Total: float64(s) * 2}}})
	}
	var clock time.Time
	eng := engine.New(&collector.Fake{Frames: frames}, engine.Config{Now: func() time.Time { return clock }})
	i := 0
	step := func(n int) {
		for ; n > 0 && i < len(frames); n-- {
			clock = frames[i].System.At
			eng.SampleSystem(context.Background())
			eng.SampleProcs(context.Background())
			i++
		}
	}
	step(4)
	m := New(eng, collector.Static{Hostname: "box", Cores: 2}, nil, testModel().th, Options{})
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 48})
	m.tbl.v.me = "dev"
	content(m)
	return m, step
}

func TestFollowPinsTheProcessAndKeepsItAfterItExits(t *testing.T) {
	m, step := followModel(t)
	selectName(t, m, "worker")
	press(m, "f")
	content(m)
	if m.tbl.rows[0].name != "worker" || !strings.Contains(content(m), "following worker") {
		t.Fatal("the followed process is pinned on top, and the title says so")
	}
	press(m, "/", "b", "u", "s", "y", "enter")
	if names := content(m); !strings.Contains(names, "worker") {
		t.Fatal("a filter never hides the followed process")
	}
	press(m, "esc") // unfollow comes before clearing the filter
	if m.tbl.follow != "" {
		t.Fatal("esc stops following")
	}
	press(m, "esc")
	content(m)
	selectName(t, m, "worker")
	press(m, "f")
	content(m)
	step(6) // worker exits
	m.Update(updateMsg{})
	out := content(m)
	if m.tbl.rows[0].name != "worker" || !m.tbl.rows[0].exited || !strings.Contains(out, "worker exited "+clock(t0.Add(8*time.Second))) || !strings.Contains(out, "peak 700 MiB") {
		t.Fatalf("an exited followed process stays, with when and its peak:\n%s", out)
	}
	press(m, "j")
	content(m)
	if m.tbl.follow != "" || !strings.Contains(content(m), "stopped following") {
		t.Fatal("moving the selection away stops following, and says so")
	}
}
