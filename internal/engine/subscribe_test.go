package engine

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/knnedy/procstream/internal/collector"
)

func fastEngine() (*Engine, *collector.Fake) {
	f := &collector.Fake{Frames: []collector.Frame{{System: sys(0, 1, 10, 0)}}}
	return New(f, Config{SystemEvery: 5 * time.Millisecond, ProcsEvery: 10 * time.Millisecond}), f
}

func runFor(e *Engine, d time.Duration) {
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	e.Run(ctx)
}

func TestNoSubscribersMeansNoSampling(t *testing.T) {
	e, f := fastEngine()
	runFor(e, 60*time.Millisecond)
	if f.Calls["System"] != 0 || f.Calls["Processes"] != 0 {
		t.Fatalf("sampled with nobody watching: %v", f.Calls)
	}
}

func TestSystemOnlyViewSkipsProcessScans(t *testing.T) {
	e, f := fastEngine()
	_, cancel := e.Subscribe(Want{System: true})
	defer cancel()
	runFor(e, 60*time.Millisecond)
	if f.Calls["System"] == 0 || f.Calls["Processes"] != 0 {
		t.Fatalf("calls = %v, want system only", f.Calls)
	}
}

func TestSlowSubscriberGetsOneMergedUpdate(t *testing.T) {
	e, _ := fastEngine()
	ch, cancel := e.Subscribe(Want{System: true, Procs: true})
	defer cancel()
	runFor(e, 60*time.Millisecond) // never reads while the engine runs
	if len(ch) != 1 {
		t.Fatalf("pending updates = %d, want 1", len(ch))
	}
	if u := <-ch; !u.System || !u.Procs {
		t.Fatalf("merged update = %+v, want both", u)
	}
}

func TestIdleSamplesLess(t *testing.T) {
	busy, fb := fastEngine()
	_, c1 := busy.Subscribe(Want{System: true})
	defer c1()
	idle, fi := fastEngine()
	_, c2 := idle.Subscribe(Want{System: true})
	defer c2()
	idle.SetIdle(true)
	runFor(busy, 100*time.Millisecond)
	runFor(idle, 100*time.Millisecond)
	if fi.Calls["System"]*3 > fb.Calls["System"] {
		t.Fatalf("idle sampled %d times vs %d awake", fi.Calls["System"], fb.Calls["System"])
	}
}

func TestSelfUsage(t *testing.T) {
	e, _ := fastEngine()
	if e.Self().RSS.OK() {
		t.Fatal("before a scan self usage must be unavailable")
	}
	e.procs = ProcSnapshot{Procs: []ProcSample{{Key: collector.Key{PID: int32(os.Getpid())}, RSS: 8 << 20}}}
	if v, ok := e.Self().RSS.Get(); !ok || v != 8<<20 {
		t.Fatalf("self rss = %v", e.Self().RSS)
	}
}
