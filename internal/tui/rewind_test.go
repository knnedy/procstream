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

// rewindModel has 5 minutes of history, one sample a second; "worker" exits at 4 minutes.
func rewindModel(t *testing.T) *Model {
	t.Helper()
	var frames []collector.Frame
	for s := 0; s <= 300; s++ {
		procs := []collector.Proc{{PID: 10, Start: 1, Name: "editor", User: "dev", RSS: 100 << 20, CPUTime: float64(s) * 0.05}}
		if s < 240 {
			procs = append(procs, collector.Proc{PID: 20, Start: 2, Name: "worker", User: "dev", RSS: 900 << 20, CPUTime: float64(s) * 0.5})
		}
		frames = append(frames, collector.Frame{Procs: procs, System: collector.System{
			At:    t0.Add(time.Duration(s) * time.Second),
			CPU:   collector.CPUTimes{Busy: float64(s) * 0.6, Total: float64(s) * 4},
			Cores: make([]collector.CPUTimes, 4), MemTotal: metric.Of(16 << 30), MemUsed: metric.Of(4 << 30),
			NetRx: metric.Of(0), NetTx: metric.Of(0), DiskRead: metric.Of(0), DiskWrite: metric.Of(0),
		}})
	}
	var clock time.Time
	eng := engine.New(&collector.Fake{Frames: frames}, engine.Config{Now: func() time.Time { return clock }})
	for _, fr := range frames {
		clock = fr.System.At
		eng.SampleSystem(context.Background())
		eng.SampleProcs(context.Background())
	}
	m := New(eng, collector.Static{Hostname: "box", Cores: 4}, nil, testModel().th, Options{})
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 48})
	m.tbl.v.me, m.tbl.v.group = "dev", false
	content(m)
	return m
}

func TestRewindKeysMoveTheCursorAndEscGoesLive(t *testing.T) {
	m := rewindModel(t)
	end := t0.Add(300 * time.Second)
	press(m, "[")
	if !m.rw.on || !m.rw.at.Equal(end.Add(-time.Second)) {
		t.Fatalf("[ steps one sample back: %v", m.rw.at.Sub(end))
	}
	press(m, "{", "{")
	if !m.rw.at.Equal(end.Add(-121 * time.Second)) {
		t.Fatalf("{ moves a minute: %v", m.rw.at.Sub(end))
	}
	press(m, "}", "]")
	if !m.rw.at.Equal(end.Add(-60 * time.Second)) {
		t.Fatalf("} and ] move forward: %v", m.rw.at.Sub(end))
	}
	for range 10 {
		press(m, "{")
	}
	if !m.rw.at.Equal(t0) {
		t.Fatalf("the cursor stops at the oldest sample: %v", m.rw.at.Sub(t0))
	}
	press(m, "esc")
	if m.rw.on || !strings.Contains(content(m), "LIVE") {
		t.Fatal("esc goes back to live")
	}
	press(m, "[", "]", "]")
	if m.rw.on {
		t.Fatal("stepping past the newest sample returns to live")
	}
	press(m, "}")
	if m.rw.on {
		t.Fatal("} from live does nothing: the future is not recorded")
	}
}

func TestFreezeHoldsTheMomentWhileSamplingGoesOn(t *testing.T) {
	m := rewindModel(t)
	press(m, "p")
	if !m.rw.on || !m.rw.at.Equal(t0.Add(300*time.Second)) || !strings.Contains(content(m), "frozen") {
		t.Fatal("p freezes at the newest sample")
	}
	press(m, "p")
	if m.rw.on {
		t.Fatal("p again goes live")
	}
}

func TestRewindShowsTheCursorsMoment(t *testing.T) {
	m := rewindModel(t)
	m.rewindTo(t0.Add(200 * time.Second))
	out := content(m)
	for _, want := range []string{clock(t0.Add(200 * time.Second)), "Processes at", "worker gone now", "REWIND", "esc", "back to live", "last 30 min"} {
		if !strings.Contains(out, want) {
			t.Errorf("rewind screen lacks %q", want)
		}
	}
	if strings.Contains(out, "● LIVE") {
		t.Error("nothing says LIVE while rewinding")
	}
	m.tbl.sel, m.tbl.picked = procID(collector.Key{PID: 20, Start: 2}), true
	if out := content(m); !strings.Contains(out, "exited "+clock(t0.Add(240 * time.Second))[:7]) || !strings.Contains(out, "you are here") {
		t.Errorf("details say when it exited and mark the cursor:\n%s", out)
	}
}

func TestClickingTheHistoryBarScrubs(t *testing.T) {
	m := rewindModel(t)
	var bar timeStrip
	for _, s := range m.strips {
		if s.y0 == m.h-2 {
			bar = s
		}
	}
	if bar.w == 0 {
		t.Fatal("the history bar is a time strip")
	}
	x := bar.x + bar.w - 1 - bar.w/30 // about one minute back on a 30 min bar
	m.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: x, Y: bar.y0})
	if d := t0.Add(300 * time.Second).Sub(m.rw.at); !m.rw.on || d < 40*time.Second || d > 80*time.Second {
		t.Fatalf("click one minute back on the bar lands %v back", d)
	}
	m.Update(tea.MouseMotionMsg{Button: tea.MouseLeft, X: x - bar.w/30, Y: bar.y0})
	if d := t0.Add(300 * time.Second).Sub(m.rw.at); d < 100*time.Second || d > 140*time.Second {
		t.Fatalf("dragging scrubs further back: %v", d)
	}
	m.Update(tea.MouseMotionMsg{Button: tea.MouseLeft, X: bar.x + bar.w + 5, Y: bar.y0 - 3})
	if m.rw.on {
		t.Fatal("dragging to the newest end, even past it and off the bar, returns to live")
	}
	m.Update(tea.MouseMotionMsg{Button: tea.MouseLeft, X: x, Y: bar.y0 + 1})
	if !m.rw.on {
		t.Fatal("still held: dragging back off the bar rewinds again")
	}
	m.Update(tea.MouseReleaseMsg{Button: tea.MouseLeft, X: x, Y: bar.y0})
	m.rw.on = false
	m.Update(tea.MouseMotionMsg{Button: tea.MouseLeft, X: x, Y: bar.y0})
	if m.rw.on {
		t.Fatal("after release, motion does nothing")
	}
}

func cpuSamples(vals ...float64) []engine.SystemSample {
	var out []engine.SystemSample
	for i, v := range vals {
		out = append(out, engine.SystemSample{At: t0.Add(time.Duration(i) * time.Second), CPU: metric.Of(v)})
	}
	return out
}

func TestSpikesFindBigAndSmallBurstsButNotNoise(t *testing.T) {
	vals := make([]float64, 120)
	for i := range vals {
		vals[i] = 0.08 + 0.04*float64(i%3)/2 // noise between 8% and 12%
	}
	for i := 30; i < 40; i++ {
		vals[i] = 0.40 // a small burst
	}
	vals[60] = 0.05 // a dip is not a spike
	for i := 90; i < 115; i++ {
		vals[i] = 0.85 // a build
		if i == 100 {
			vals[i] = 0.2 // a 1 s dip does not split it
		}
	}
	sp := spikes(cpuSamples(vals...), chartCPU, 2*time.Second)
	if len(sp) != 2 || !sp[0].Equal(t0.Add(32*time.Second)) || !sp[1].Equal(t0.Add(92*time.Second)) {
		t.Fatalf("spikes = %v", sp)
	}
	if sp := spikes(cpuSamples(vals[:25]...), chartCPU, 2*time.Second); len(sp) != 0 {
		t.Fatalf("noise alone has no spikes: %v", sp)
	}
}

func TestMarksNameAMomentAndJumpBack(t *testing.T) {
	m := rewindModel(t)
	m.rewindTo(t0.Add(100 * time.Second))
	press(m, "m", "a")
	if !strings.Contains(content(m), "mark a at "+clock(t0.Add(100*time.Second))) {
		t.Fatal("setting a mark says so")
	}
	press(m, "esc", "'", "a")
	if !m.rw.on || !m.rw.at.Equal(t0.Add(100*time.Second)) {
		t.Fatalf("' a jumps to the mark: %v", m.rw.at)
	}
	press(m, "'", "b")
	if !strings.Contains(content(m), "no mark b") {
		t.Fatal("an unknown mark says so")
	}
	press(m, "m", "esc")
	if m.pending != "" || len(m.marks) != 1 {
		t.Fatal("esc cancels a mark")
	}
}

func TestCompareListsWhatChangedByApp(t *testing.T) {
	m := rewindModel(t)
	m.rewindTo(t0.Add(200 * time.Second))
	press(m, "c")
	out := content(m)
	for _, want := range []string{"Compare", clock(t0.Add(200 * time.Second)), "1m40s apart", "EXITED", "worker", "peak 900 MiB", "esc  close"} {
		if !strings.Contains(out, want) {
			t.Errorf("compare lacks %q", want)
		}
	}
	press(m, "j")
	if !m.comparing {
		t.Fatal("compare is modal: other keys do nothing")
	}
	press(m, "esc")
	if m.comparing || !m.rw.on {
		t.Fatal("esc closes compare and stays at the cursor")
	}
	press(m, "esc", "c")
	if !strings.Contains(content(m), "5m apart") {
		t.Fatal("from live, compare looks 5 minutes back")
	}
}
