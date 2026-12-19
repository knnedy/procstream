package engine

import (
	"context"
	"runtime"
	"strconv"
	"testing"
	"time"

	"github.com/knnedy/procstream/internal/collector"
	"github.com/knnedy/procstream/internal/metric"
)

func TestRingOverwritesOldest(t *testing.T) {
	r := newRing[int](3)
	for i := 1; i <= 5; i++ {
		r.push(i)
	}
	if r.len() != 3 || r.at(0) != 3 || r.at(2) != 5 {
		t.Fatalf("ring = %d items, first %d last %d", r.len(), r.at(0), r.at(2))
	}
}

func snapAt(sec int, procs ...ProcSample) ProcSnapshot {
	return ProcSnapshot{At: t0.Add(time.Duration(sec) * time.Second), Procs: procs}
}

func p(pid int32, start int64, name string, cpu float64) ProcSample {
	return ProcSample{Key: collector.Key{PID: pid, Start: start}, Name: name, CPU: metric.Of(cpu), RSS: 4096, Threads: 1}
}

func TestEventsForStartsExitsAndPIDReuse(t *testing.T) {
	h := newHistory(Config{}.withDefaults())
	if evs := h.addSnapshot(snapAt(0, p(1, 1, "init", 0), p(7, 5, "old", 1))); len(evs) != 0 {
		t.Fatalf("first snapshot must not report everything as started: %v", evs)
	}
	// 7 exits and its PID is reused by a new process; 9 starts.
	evs := h.addSnapshot(snapAt(2, p(1, 1, "init", 0), p(7, 99, "new", 1), p(9, 100, "go", 50)))
	var got []string
	for _, e := range evs {
		k := "start "
		if e.Kind == Exited {
			k = "exit "
		}
		got = append(got, k+e.Name)
	}
	want := map[string]bool{"exit old": true, "start new": true, "start go": true}
	if len(got) != 3 {
		t.Fatalf("events = %v", got)
	}
	for _, g := range got {
		if !want[g] {
			t.Fatalf("unexpected event %q in %v", g, got)
		}
	}
}

func TestProcsAtFindsTheMomentForRewind(t *testing.T) {
	e := New(&collector.Fake{}, Config{})
	e.hist.addSnapshot(snapAt(0, p(1, 1, "a", 10)))
	e.hist.addSnapshot(snapAt(2, p(1, 1, "a", 20)))
	e.hist.addSnapshot(snapAt(4, p(1, 1, "a", 30)))
	got, ok := e.ProcsAt(t0.Add(3 * time.Second))
	if !ok || !got.At.Equal(t0.Add(2*time.Second)) {
		t.Fatalf("ProcsAt(3s) = %v %v, want the 2s snapshot", got.At, ok)
	}
	near(t, "cpu at 3s", got.Procs[0].CPU, 20)
	if got.Procs[0].Name != "a" || got.Procs[0].RSS != 4096 {
		t.Fatalf("expanded = %+v", got.Procs[0])
	}
	if _, ok := e.ProcsAt(t0.Add(-time.Second)); ok {
		t.Fatal("before history begins there is no snapshot")
	}
	series := e.ProcCPU(collector.Key{PID: 1, Start: 1}, t0, t0.Add(4*time.Second))
	if len(series) != 3 {
		t.Fatalf("series len %d", len(series))
	}
	near(t, "series last", series[2].Value, 30)
	rss := e.ProcRSS(collector.Key{PID: 1, Start: 1}, t0, t0.Add(4*time.Second))
	if len(rss) != 3 || rss[0].Value.Or(0) != 4096 {
		t.Fatalf("rss series = %+v", rss)
	}
	if e.ProcRSS(collector.Key{PID: 9, Start: 9}, t0, t0.Add(4*time.Second)) != nil {
		t.Fatal("an unknown process has no memory history")
	}
}

func TestOldDetailsAreForgotten(t *testing.T) {
	h := newHistory(Config{History: 6 * time.Second, ProcsEvery: 2 * time.Second, SystemEvery: time.Second}) // 3 snapshots
	h.addSnapshot(snapAt(0, p(5, 1, "gone", 1)))
	for i := 1; i <= 4; i++ {
		h.addSnapshot(snapAt(i*2, p(1, 1, "init", 0)))
	}
	if len(h.info) != 1 {
		t.Fatalf("info has %d entries, want only init once 'gone' left the window", len(h.info))
	}
}

// TestHistoryMemory fills 30 minutes of 320 processes and reports the heap it uses.
func TestHistoryMemory(t *testing.T) {
	if testing.Short() {
		t.Skip("slow")
	}
	cfg := Config{}.withDefaults()
	runtime.GC()
	var before runtime.MemStats
	runtime.ReadMemStats(&before)
	h := newHistory(cfg)
	procs := make([]ProcSample, 320)
	for i := range procs {
		procs[i] = ProcSample{Key: collector.Key{PID: int32(i + 1), Start: 1}, Name: "proc" + strconv.Itoa(i),
			User: "kenny", Cmd: "/usr/bin/something --flag " + strconv.Itoa(i), CPU: metric.Of(1.5), RSS: 50 << 20, Threads: 4}
	}
	for i := 0; i < int(cfg.History/cfg.ProcsEvery); i++ {
		h.addSnapshot(ProcSnapshot{At: t0.Add(time.Duration(i) * cfg.ProcsEvery), Procs: procs})
	}
	for i := 0; i < int(cfg.History/cfg.SystemEvery); i++ {
		h.addSystem(SystemSample{At: t0.Add(time.Duration(i) * time.Second), Cores: make([]metric.Value, 8)})
	}
	runtime.GC()
	var after runtime.MemStats
	runtime.ReadMemStats(&after)
	mib := float64(after.HeapAlloc-before.HeapAlloc) / (1 << 20)
	t.Logf("30 min history, 320 processes: %.1f MiB", mib)
	if mib > 15 {
		t.Fatalf("history uses %.1f MiB; budget is 15", mib)
	}
	runtime.KeepAlive(h)
}

func TestEngineRecordsEventsWhileSampling(t *testing.T) {
	f := &collector.Fake{Frames: []collector.Frame{
		{Procs: []collector.Proc{{PID: 1, Start: 1, Name: "init"}}},
		{Procs: []collector.Proc{{PID: 1, Start: 1, Name: "init"}, {PID: 2, Start: 2, Name: "make"}}},
	}}
	e, clock := procEngine(f.Frames)
	ctx := context.Background()
	fk := e.c.(*collector.Fake)
	fk.System(ctx)
	e.SampleProcs(ctx)
	*clock = clock.Add(2 * time.Second)
	fk.System(ctx)
	e.SampleProcs(ctx)
	evs := e.Events(t0, t0.Add(time.Minute))
	if len(evs) != 1 || evs[0].Name != "make" || evs[0].Kind != Started {
		t.Fatalf("events = %+v", evs)
	}
}

func TestPeakRemembersTheHighestValues(t *testing.T) {
	e := New(&collector.Fake{}, Config{})
	k := collector.Key{PID: 9, Start: 1}
	big := p(9, 1, "go", 80)
	big.RSS = 300 << 20
	e.hist.addSnapshot(snapAt(0, p(9, 1, "go", 5)))
	e.hist.addSnapshot(snapAt(2, big))
	e.hist.addSnapshot(snapAt(4, p(9, 1, "go", 1)))
	cpu, rss, ok := e.Peak(k)
	if !ok || cpu != 80 || rss != 300<<20 {
		t.Fatalf("Peak = %v %v %v", cpu, rss, ok)
	}
	if _, _, ok := e.Peak(collector.Key{PID: 1}); ok {
		t.Fatal("unknown process has no peak")
	}
}

func TestCPUSeriesManyMatchesOneAtATime(t *testing.T) {
	e := New(&collector.Fake{}, Config{})
	for i := 0; i < 6; i++ {
		procs := []ProcSample{p(1, 1, "a", float64(i))}
		if i%2 == 0 {
			procs = append(procs, p(2, 1, "b", float64(10*i)))
		}
		e.hist.addSnapshot(snapAt(i*2, procs...))
	}
	keys := []collector.Key{{PID: 1, Start: 1}, {PID: 2, Start: 1}}
	from, to := t0.Add(2*time.Second), t0.Add(8*time.Second)
	many := e.ProcCPUMany(keys, from, to)
	for _, k := range keys {
		one := e.ProcCPU(k, from, to)
		if len(one) != len(many[k]) {
			t.Fatalf("%v: %d points one at a time, %d batched", k, len(one), len(many[k]))
		}
		for i := range one {
			if one[i].At != many[k][i].At || one[i].Value != many[k][i].Value {
				t.Fatalf("%v point %d: %v vs %v", k, i, one[i], many[k][i])
			}
		}
	}
}
