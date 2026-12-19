package demo

import (
	"context"
	"testing"
	"time"

	"github.com/knnedy/procstream/internal/collector"
	"github.com/knnedy/procstream/internal/engine"
)

var t0 = time.Date(2026, 12, 19, 14, 15, 33, 0, time.UTC)

func TestPrefillThenLive(t *testing.T) {
	l := New(t0)
	eng := engine.New(l, engine.Config{Now: l.Now})
	l.Prefill(context.Background(), eng)
	hist := eng.SystemHistory(t0, t0.Add(time.Hour))
	if len(hist) != int(Recorded/time.Second) {
		t.Fatalf("%d samples, want %d", len(hist), int(Recorded/time.Second))
	}
	last := hist[len(hist)-1]
	if cpu, ok := last.CPU.Get(); !ok || cpu < 0.7 {
		t.Errorf("the build is running at the end of the recording: cpu %v", last.CPU)
	}
	if now := l.Now(); now.Before(last.At) || now.Sub(last.At) > 2*time.Second {
		t.Errorf("live time carries on from the recording: %v after %v", now, last.At)
	}
	if _, err := eng.SampleSystem(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestBuildEndsAndKillRemoves(t *testing.T) {
	l := New(t0)
	names := func(at time.Duration) map[string]int {
		l.virt = t0.Add(at)
		ps, _ := l.Processes(context.Background())
		n := map[string]int{}
		for _, p := range ps {
			n[p.Name]++
		}
		return n
	}
	if n := names(700 * time.Second); n["cargo"] != 1 || n["rustc"] != 3 || n["chrome"] != 0 {
		t.Fatalf("during the build: %v", n)
	}
	if n := names(1100 * time.Second); n["cargo"] != 0 || n["rustc"] != 0 || n["firefox"] != 9 {
		t.Fatalf("after the build: %v", n)
	}
	l.Kill([]collector.Key{{PID: 5100}})
	if n := names(1102 * time.Second); n["firefox"] != 8 {
		t.Fatalf("a killed demo process is gone: %v", n)
	}
}

func TestOthersFilesNeedRoot(t *testing.T) {
	l := New(t0)
	if in := l.Inspect(context.Background(), collector.Key{PID: 1571}); in.FilesErr != collector.ErrNeedsRoot {
		t.Error("containerd is root's: its files say why they are hidden")
	}
	if in := l.Inspect(context.Background(), collector.Key{PID: 6200}); len(in.Sockets) != 1 || in.Sockets[0].Port != 3000 {
		t.Error("code listens on 3000")
	}
	if pids, _, _ := l.PortOwners(context.Background(), 3000); len(pids) != 1 || pids[0] != 6200 {
		t.Error("the palette finds port 3000's owner")
	}
}
