package engine

import (
	"testing"
	"time"

	"github.com/knnedy/procstream/internal/collector"
	"github.com/knnedy/procstream/internal/metric"
)

// fill stores one snapshot every 2 s for 10 minutes; rss gives each process's memory at second s.
func fill(e *Engine, rss map[int32]func(s int) uint64) {
	for s := 0; s <= 600; s += 2 {
		var ps []ProcSample
		for pid, f := range rss {
			ps = append(ps, ProcSample{Key: collector.Key{PID: pid, Start: 1}, Name: "p", CPU: metric.Of(0), RSS: f(s)})
		}
		e.hist.addSnapshot(snapAt(s, ps...))
	}
}

func TestLeakWatchFindsSteadyGrowthOnly(t *testing.T) {
	e := New(&collector.Fake{}, Config{})
	const mib = 1 << 20
	fill(e, map[int32]func(int) uint64{
		1: func(s int) uint64 { return 500*mib + uint64(s)*mib/2 },                                       // +300 MiB over 10 min, steadily
		2: func(int) uint64 { return 900 * mib },                                                         // flat
		3: func(s int) uint64 { return 200*mib + boolMiB(s > 300)*400 },                                  // one jump, not a leak
		4: func(s int) uint64 { return 100*mib + uint64(s)*mib/40 },                                      // steady but only +15 MiB
		5: func(s int) uint64 { return 100*mib + uint64(min(s, 400))*mib - uint64(max(0, s-400))*mib*2 }, // grew, then freed
	})
	g := e.Growth(t0.Add(600 * time.Second))
	if v := g[collector.Key{PID: 1, Start: 1}]; v < 290*mib || v > 310*mib {
		t.Fatalf("steady grower: %.0f MiB/10m, want about 300", v/mib)
	}
	for _, pid := range []int32{2, 3, 4, 5} {
		if _, ok := g[collector.Key{PID: pid, Start: 1}]; ok {
			t.Errorf("pid %d flagged as growing", pid)
		}
	}
}

func boolMiB(b bool) uint64 {
	if b {
		return 1 << 20
	}
	return 0
}
