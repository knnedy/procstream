//go:build linux

package engine

import (
	"context"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/knnedy/procstream/internal/collector"
)

// TestFootprint measures real CPU and memory with full history. Opt in, it takes ~75s:
// PROCSTREAM_FOOTPRINT=1 go test -run Footprint -v ./internal/engine/
func TestFootprint(t *testing.T) {
	if os.Getenv("PROCSTREAM_FOOTPRINT") == "" {
		t.Skip("set PROCSTREAM_FOOTPRINT=1")
	}
	e := New(collector.NewGopsutil(), Config{})
	ctx := context.Background()
	fill := time.Now()
	for range int(e.cfg.History / e.cfg.ProcsEvery) { // real scans, so history holds real data
		e.SampleProcs(ctx)
	}
	for range int(e.cfg.History / e.cfg.SystemEvery) {
		e.SampleSystem(ctx)
	}
	t.Logf("filled 30 min of history in %v, %d processes", time.Since(fill).Round(time.Millisecond), len(e.LatestProcs().Procs))

	_, cancel := e.Subscribe(Want{System: true, Procs: true})
	defer cancel()
	run, stop := context.WithTimeout(ctx, 60*time.Second)
	defer stop()
	before := cpuSeconds()
	begin := time.Now()
	e.Run(run)
	cpu := (cpuSeconds() - before) / time.Since(begin).Seconds() * 100
	t.Logf("steady state: %.2f%% of one core; RSS %s, peak %s", cpu, status("VmRSS"), status("VmHWM"))
	if cpu > 2 {
		t.Errorf("CPU %.2f%% is over the 2%% budget", cpu)
	}
}

func cpuSeconds() float64 {
	var ru syscall.Rusage
	syscall.Getrusage(syscall.RUSAGE_SELF, &ru)
	tv := func(t syscall.Timeval) float64 { return float64(t.Sec) + float64(t.Usec)/1e6 }
	return tv(ru.Utime) + tv(ru.Stime)
}

func status(field string) string {
	b, _ := os.ReadFile("/proc/self/status")
	for _, l := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(l, field+":"); ok {
			return strings.TrimSpace(v)
		}
	}
	return "?"
}
