package tui

import (
	"context"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/knnedy/procstream/internal/collector"
	"github.com/knnedy/procstream/internal/engine"
	"github.com/knnedy/procstream/internal/metric"
	"github.com/knnedy/procstream/internal/theme"
)

// slowSamples is n quiet seconds, changed by f.
func slowSamples(n int, f func(i int, s *engine.SystemSample)) []engine.SystemSample {
	out := make([]engine.SystemSample, n)
	for i := range out {
		out[i] = engine.SystemSample{At: t0.Add(time.Duration(i) * time.Second), CPU: metric.Of(0.1),
			MemUsed: metric.Of(4), MemTotal: metric.Of(10), SwapUsed: metric.Of(0), SwapTotal: metric.Of(10),
			DiskRead: metric.Of(0), DiskWrite: metric.Of(0), Temp: metric.Of(50)}
		f(i, &out[i])
	}
	return out
}

func TestSlowdownsAreFoundOnceEach(t *testing.T) {
	in := func(i, a, b int) bool { return i >= a && i < b }
	got := findSlowdowns(slowSamples(600, func(i int, s *engine.SystemSample) {
		if in(i, 100, 160) || in(i, 168, 200) { // a short dip does not split it
			s.CPU, s.Temp = metric.Of(1), metric.Of(95) // hot because busy: one row
		}
		if in(i, 250, 254) { // too short for a 10 s average
			s.CPU = metric.Of(1)
		}
		if in(i, 300, 340) {
			s.DiskWrite = metric.Of(200 << 20)
		}
		if in(i, 400, 440) {
			s.MemUsed, s.SwapUsed = metric.Of(9.5), metric.Of(6) // full memory and swap: one row
		}
		if in(i, 500, 520) {
			s.Temp = metric.Of(97)
		}
		if i >= 570 {
			s.CPU = metric.Of(0.9)
		}
	}))
	want := []diagKind{diagCPU, diagHot, diagMem, diagDisk, diagCPU}
	if len(got) != len(want) {
		t.Fatalf("found %d, want %d: %+v", len(got), len(want), got)
	}
	for i, d := range got {
		if d.kind != want[i] || d.now != (i == 0) || d.earlier || d.swap {
			t.Errorf("row %d: %+v, want kind %v", i, d, want[i])
		}
		if d.worstAt.Before(d.start) || d.worstAt.After(d.end) {
			t.Errorf("row %d: worst %v outside %v to %v", i, d.worstAt, d.start, d.end)
		}
	}
	if d := got[4]; d.worst < 0.99 || d.end.Sub(d.start) < 85*time.Second || d.end.Sub(d.start) > 105*time.Second {
		t.Errorf("the first build: worst %.2f, lasted %v", d.worst, d.end.Sub(d.start))
	}
}

func TestSlowdownsEdges(t *testing.T) {
	quiet := func(int, *engine.SystemSample) {}
	if got := findSlowdowns(slowSamples(300, quiet)); len(got) != 0 {
		t.Errorf("a quiet machine: %+v", got)
	}
	if got := findSlowdowns(nil); len(got) != 0 {
		t.Errorf("no history: %+v", got)
	}
	got := findSlowdowns(slowSamples(60, func(i int, s *engine.SystemSample) { s.CPU = metric.Of(0.9) }))
	if len(got) != 1 || !got[0].earlier || !got[0].now {
		t.Errorf("busy throughout: %+v", got)
	}
	got = findSlowdowns(slowSamples(60, func(i int, s *engine.SystemSample) { s.CPU, s.Gap = metric.Of(0.9), i == 30 }))
	if len(got) != 2 {
		t.Errorf("a suspend ends a slowdown: %+v", got)
	}
	got = findSlowdowns(slowSamples(60, func(i int, s *engine.SystemSample) {
		s.CPU, s.Temp, s.DiskRead = metric.Unavailable("x"), metric.Unavailable("x"), metric.Unavailable("x")
		s.SwapUsed = metric.Of(6)
	}))
	if len(got) != 1 || !got[0].swap {
		t.Errorf("only swap is readable and high: %+v", got)
	}
}

func slowModel(t *testing.T, w, h int) *Model {
	t.Helper()
	l, eng, static := playDemo()
	local, user := time.Local, userName
	t.Cleanup(func() { time.Local, userName = local, user })
	time.Local = time.UTC
	m := New(eng, static, nil, theme.New(theme.Dark, theme.TrueColor, true), Options{NoMotion: true, Demo: l})
	m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	m.View()
	return m
}

func TestSlowdownsNameTheBuildAndRewindToIt(t *testing.T) {
	m := slowModel(t, 160, 48)
	line := content(m)
	press(m, "i")
	out := content(m)
	if !strings.Contains(out, "Slowdowns") || !strings.Contains(out, "cargo") || !strings.Contains(out, "● now") {
		t.Fatalf("the running build is listed with its cause:\n%s", out)
	}
	if !strings.Contains(line, "cargo (") {
		t.Fatal("the what's wrong line blames the same app")
	}
	worst := m.slow.list[0].worstAt
	press(m, "enter")
	if m.slow != nil || !m.rw.on || m.rw.at.Sub(worst).Abs() > time.Second {
		t.Fatalf("enter closes the list and rewinds to the worst moment: %v, want %v", m.rw.at, worst)
	}
	content(m)
	found := false
	for _, p := range m.tbl.rows[m.selIndex()].members {
		found = found || p.Name == "cargo"
	}
	if !found && m.tbl.rows[m.selIndex()].name != "cargo" {
		t.Errorf("the app behind it is selected, not %q", m.tbl.rows[m.selIndex()].name)
	}
	press(m, "i") // a click does the same, and the list still covers up to now
	content(m)
	if !m.slow.list[0].now {
		t.Error("opened while rewinding, the list still ends at now")
	}
	r := m.slowRect()
	m.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: r.X + 5, Y: m.slow.y0})
	if m.slow != nil {
		t.Error("a click on a row rewinds")
	}
	press(m, "i", "esc")
	if m.slow != nil || !m.rw.on {
		t.Error("esc closes only the list")
	}
}

func TestSlowdownsScrollAndEmpty(t *testing.T) {
	m := slowModel(t, 80, 24)
	press(m, "i")
	one := m.slow.list[0]
	m.slow.list = m.slow.list[:1]
	for range 39 {
		m.slow.list = append(m.slow.list, one)
	}
	press(m, "G")
	content(m)
	if st := m.slow; st.cur != 39 || st.off+st.rows != 40 {
		t.Errorf("G shows the last row: cur %d off %d rows %d", st.cur, st.off, st.rows)
	}
	press(m, "g")
	content(m)
	if m.slow.off != 0 {
		t.Error("g goes back to the top")
	}
	e := testModel()
	e.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	press(e, "i", "j", "enter")
	if out := content(e); !strings.Contains(out, "nothing slowed this machine") || e.slow == nil {
		t.Errorf("empty list:\n%s", out)
	}
}

// busyModel plays a minute of a full 4-core CPU and 100 MiB/s of reads, shared equally by n apps.
func busyModel(n int, diskHidden bool) *Model {
	clock := t0
	fake := &collector.Fake{}
	for i := range 60 {
		sec := float64(i)
		f := collector.Frame{System: collector.System{At: t0.Add(time.Duration(i) * time.Second),
			CPU: collector.CPUTimes{Busy: 4 * sec, Total: 4 * sec}, Cores: make([]collector.CPUTimes, 4),
			DiskRead: metric.Of(sec * 100 * (1 << 20)), DiskWrite: metric.Of(0)}}
		for c := range f.System.Cores {
			f.System.Cores[c] = collector.CPUTimes{Busy: sec, Total: sec}
		}
		for a := range n {
			p := collector.Proc{PID: int32(100 + a), PPID: 1, Name: "app" + strconv.Itoa(a), Start: 1, CPUTime: 4 * sec / float64(n),
				DiskRead: metric.Of(sec * 100 * (1 << 20) / float64(n)), DiskWrite: metric.Of(0)}
			if diskHidden {
				p.DiskRead, p.DiskWrite = metric.Unavailable("needs root"), metric.Unavailable("needs root")
			}
			f.Procs = append(f.Procs, p)
		}
		fake.Frames = append(fake.Frames, f)
	}
	eng := engine.New(fake, engine.Config{Now: func() time.Time { return clock }})
	for _, f := range fake.Frames {
		clock = f.System.At
		eng.SampleSystem(context.Background())
		eng.SampleProcs(context.Background())
	}
	m := New(eng, collector.Static{Cores: 4}, nil, testModel().th, Options{})
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 48})
	return m
}

func TestBlameNamesAnAppOnlyWhenOneStandsOut(t *testing.T) {
	was := ioIsDisk
	t.Cleanup(func() { ioIsDisk = was })
	for _, c := range []struct {
		name         string
		apps         int
		hidden, disk bool
		cpu, io      string
	}{
		{"one app", 1, false, true, "app0", "app0"},
		{"twenty apps", 20, false, true, "spread over many", "spread over many"},
		{"disk hidden", 1, true, true, "app0", "not visible by app"},
		{"windows", 1, false, false, "app0", "not visible by app"},
	} {
		ioIsDisk = c.disk
		m := busyModel(c.apps, c.hidden)
		m.openSlowdowns()
		got := map[diagKind]string{}
		for _, d := range m.slow.list {
			got[d.kind] = d.cause[0].text
			if named := strings.HasPrefix(d.cause[0].text, "app"); named != (d.culprit != collector.Key{}) {
				t.Errorf("%s: selects an app only when it names one: %+v", c.name, d)
			}
		}
		if !strings.HasPrefix(got[diagCPU], c.cpu) || !strings.HasPrefix(got[diagDisk], c.io) {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}

// PROCSTREAM_SLOWCOST=1 go test -run SlowdownCost -v ./internal/tui: 30 min of history.
func TestSlowdownCost(t *testing.T) {
	if os.Getenv("PROCSTREAM_SLOWCOST") == "" {
		t.Skip("set PROCSTREAM_SLOWCOST")
	}
	m := slowModel(t, 160, 48)
	start := time.Now()
	for range 20 {
		m.openSlowdowns()
	}
	t.Logf("opening costs %v (%d rows, %v kept)", time.Since(start)/20, len(m.slow.list), m.slow.span)
}
