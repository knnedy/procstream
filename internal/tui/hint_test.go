package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/knnedy/procstream/internal/engine"
	"github.com/knnedy/procstream/internal/metric"
)

func bar(m *Model) string {
	lines := strings.Split(strings.TrimRight(content(m), "\n"), "\n")
	return lines[len(lines)-1]
}

func TestKeyBarKeepsWhatMatters(t *testing.T) {
	for _, c := range []struct {
		w, h int
		want []string
	}{
		{160, 48, []string{"open group", "sort", "open files", "rewind", "slowdowns", "all commands", "help", "quit"}},
		{120, 30, []string{"open group", "sort", "open files", "rewind", "slowdowns", "all commands", "help", "quit"}},
		{80, 24, []string{"details", "kill", "rewind", "slowdowns", "help", "quit"}},
	} {
		m := slowModel(t, c.w, c.h)
		got := bar(m)
		for _, k := range c.want {
			if !strings.Contains(got, k) {
				t.Errorf("%dx%d lacks %q: %s", c.w, c.h, k, got)
			}
		}
	}
}

func TestCalmLineCountsSlowdowns(t *testing.T) {
	m := slowModel(t, 160, 48)
	if !m.slowSeen.at.IsZero() {
		t.Error("trouble on the line clears the count, so it is fresh once over")
	}
	at := m.eng.LatestSystem().At
	quiet := engine.SystemSample{At: at, CPU: metric.Of(0.05), Cores: make([]metric.Value, 4)}
	line := func(n int) string {
		m.slowSeen = slowSeen{at: at, n: n, kept: 30 * time.Minute}
		m.diag = diagState{}
		_, segs := m.diagnose(quiet, []engine.SystemSample{quiet}, nil)
		s := ""
		for _, g := range segs {
			s += g.text
		}
		return s
	}
	for n, want := range map[int]string{1: "1 slowdown in the last 30 min", 2: "2 slowdowns in the last 30 min"} {
		if got := line(n); !strings.HasSuffix(got, want) {
			t.Errorf("%d: %q", n, got)
		}
	}
	if got := line(0); strings.Contains(got, "slowdown") {
		t.Errorf("none: %q", got)
	}
	m.mo.rewind = true
	if got := line(2); strings.Contains(got, "slowdown") {
		t.Errorf("a past moment is judged alone: %q", got)
	}
	m.mo.rewind, m.slowSeen = false, slowSeen{}
	if n, _ := m.slowCount(at); n != 2 {
		t.Errorf("the demo holds a backup and a build, counted %d", n)
	}
}

func BenchmarkSlowCount(b *testing.B) {
	all := slowSamples(1800, func(int, *engine.SystemSample) {})
	for b.Loop() {
		findSlowdowns(all)
	}
}
