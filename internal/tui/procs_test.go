package tui

import (
	"math"
	"strings"
	"testing"

	"github.com/knnedy/procstream/internal/collector"
	"github.com/knnedy/procstream/internal/engine"
	"github.com/knnedy/procstream/internal/metric"
	"github.com/knnedy/procstream/internal/theme"
)

func proc(pid, ppid int32, start int64, name, user string, cpu float64, rss uint64) engine.ProcSample {
	p := engine.ProcSample{Key: collector.Key{PID: pid, Start: start}, PPID: ppid, Name: name, User: user,
		UID: 1000, CPU: metric.Of(cpu), RSS: rss, Threads: 2, Cmd: "/usr/bin/" + name}
	if user == "root" {
		p.UID = 0
	}
	if math.IsNaN(cpu) {
		p.CPU = metric.Unavailable("warming up")
	}
	return p
}

var sample = []engine.ProcSample{
	proc(1, 0, 1, "systemd", "root", 0.1, 10<<20),
	proc(10, 1, 100, "chrome", "kenny", 20, 300<<20),
	proc(11, 10, 110, "chrome", "kenny", 15, 200<<20),
	proc(12, 10, 120, "chrome", "kenny", math.NaN(), 100<<20),
	proc(20, 1, 200, "go", "kenny", 50, 120<<20),
	proc(30, 1, 300, "postgres", "postgres", 1, 40<<20),
}

func baseView() view {
	return view{group: true, sort: byCPU, desc: true, expanded: map[string]bool{}, me: "kenny", glyph: theme.GlyphsFor(true)}
}

func names(rs []row) string {
	var out []string
	for _, r := range rs {
		out = append(out, r.prefix+r.name)
	}
	return strings.Join(out, ",")
}

func TestGroupingSumsAndKeepsSingletonsAsProcesses(t *testing.T) {
	rs := buildRows(sample, baseView())
	if got := names(rs); got != "go,chrome,postgres,systemd" {
		t.Fatalf("order = %s", got)
	}
	ch := rs[1]
	if !ch.group || ch.count != 3 || ch.cpu != 35 || ch.rss != 600<<20 || ch.threads != 6 || ch.id != "g:chrome" {
		t.Fatalf("chrome group = %+v", ch)
	}
	if rs[0].group || rs[0].id != "p:20:200" {
		t.Fatal("a name with one process is a process row, not a group")
	}
	if !rs[2].risky || !rs[3].risky || rs[0].risky {
		t.Fatal("other users and root are risky; my own processes are not")
	}
}

func TestExpandedGroupListsChildren(t *testing.T) {
	v := baseView()
	v.expanded["g:chrome"] = true
	rs := buildRows(sample, v)
	if got := names(rs); got != "go,chrome,├ chrome,├ chrome,└ chrome,postgres,systemd" {
		t.Fatalf("rows = %s", got)
	}
	if !rs[1].open || rs[2].cpu != 20 || !math.IsNaN(rs[4].cpu) {
		t.Fatalf("children not sorted by CPU with warming-up last: %v %v", rs[2].cpu, rs[4].cpu)
	}
}

func TestSortColumnsAndDirection(t *testing.T) {
	v := baseView()
	v.group = false
	v.sort, v.desc = byMem, true
	if got := names(buildRows(sample, v)); !strings.HasPrefix(got, "chrome,chrome,go") {
		t.Fatalf("by memory = %s", got)
	}
	v.sort, v.desc = byName, false
	if got := names(buildRows(sample, v)); got != "chrome,chrome,chrome,go,postgres,systemd" {
		t.Fatalf("by name = %s", got)
	}
	v.sort, v.desc = byPID, true
	if got := buildRows(sample, v); got[0].key.PID != 30 || got[len(got)-1].key.PID != 1 {
		t.Fatalf("by pid desc starts %d", got[0].key.PID)
	}
}

func TestFilterMatchesNameCommandAndUser(t *testing.T) {
	v := baseView()
	for f, want := range map[string]string{"CHROME": "chrome", "postgres": "postgres", "bin/go": "go", "root": "systemd", "nothing": ""} {
		v.filter = f
		if got := names(buildRows(sample, v)); got != want {
			t.Errorf("filter %q = %q, want %q", f, got, want)
		}
	}
}

func TestTreeNestsAndHandlesReusedParents(t *testing.T) {
	v := baseView()
	v.tree, v.sort, v.desc = true, byPID, false
	ps := append([]engine.ProcSample(nil), sample...)
	ps = append(ps, proc(40, 20, 50, "orphan", "kenny", 0, 1<<20)) // started before "parent" 20: PID reuse
	got := names(buildRows(ps, v))
	want := "systemd,├ chrome,│ ├ chrome,│ └ chrome,├ go,└ postgres,orphan"
	if got != want {
		t.Fatalf("tree:\n%s\nwant:\n%s", got, want)
	}
	v.filter = "go" // parent hidden by the filter: the child becomes a root, not lost
	if got := names(buildRows(ps, v)); got != "go" {
		t.Fatalf("filtered tree = %s", got)
	}
}

func TestASCIITreeGlyphs(t *testing.T) {
	v := baseView()
	v.tree, v.sort, v.desc, v.glyph = true, byPID, false, theme.GlyphsFor(false)
	if got := names(buildRows(sample[:3], v)); got != "systemd,` chrome,  ` chrome" {
		t.Fatalf("ascii tree = %q", got)
	}
}
