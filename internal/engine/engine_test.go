package engine

import (
	"context"
	"math"
	"runtime"
	"testing"
	"time"

	"github.com/knnedy/procstream/internal/collector"
	"github.com/knnedy/procstream/internal/metric"
)

var t0 = time.Unix(1_800_000_000, 0)

func sys(at time.Duration, busy, total float64, rx float64) collector.System {
	return collector.System{
		At:    t0.Add(at),
		CPU:   collector.CPUTimes{Busy: busy, Total: total},
		Cores: []collector.CPUTimes{{Busy: busy / 2, Total: total / 2}, {Busy: busy / 2, Total: total / 2}},
		NetRx: metric.Of(rx), NetTx: metric.Of(rx / 10),
		DiskRead: metric.Of(0), DiskWrite: metric.Of(0),
		MemTotal: metric.Of(100),
	}
}

func near(t *testing.T, name string, v metric.Value, want float64) {
	t.Helper()
	got, ok := v.Get()
	if !ok {
		t.Fatalf("%s unavailable (%s), want %v", name, v.Reason(), want)
	}
	if math.Abs(got-want) > 1e-6 {
		t.Fatalf("%s = %v, want %v", name, got, want)
	}
}

func TestFirstSampleIsWarmingUpNotZero(t *testing.T) {
	e := New(&collector.Fake{Frames: []collector.Frame{{System: sys(0, 10, 100, 1000)}}}, Config{})
	s, err := e.SampleSystem(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if s.CPU.OK() || s.NetRx.OK() {
		t.Fatal("rates on the first sample must be unavailable, not 0")
	}
	if !s.MemTotal.OK() {
		t.Fatal("absolute values are available immediately")
	}
}

func TestRatesUseElapsedTimeNotTicks(t *testing.T) {
	// Two samples 2s apart: 4000 bytes received is 2000 B/s, not 4000 "per tick".
	f := &collector.Fake{Frames: []collector.Frame{
		{System: sys(0, 10, 100, 1000)},
		{System: sys(2*time.Second, 40, 200, 5000)},
	}}
	e := New(f, Config{SystemEvery: 2 * time.Second})
	ctx := context.Background()
	e.SampleSystem(ctx)
	s, _ := e.SampleSystem(ctx)
	near(t, "net rx", s.NetRx, 2000)
	near(t, "net tx", s.NetTx, 200)
	near(t, "cpu", s.CPU, 0.3) // 30 busy of 100 elapsed
	near(t, "core0", s.Cores[0], 0.3)
}

func TestCounterResetIsUnavailableNotHuge(t *testing.T) {
	f := &collector.Fake{Frames: []collector.Frame{
		{System: sys(0, 10, 100, 9000)},
		{System: sys(time.Second, 20, 200, 100)}, // interface restarted
	}}
	e := New(f, Config{})
	ctx := context.Background()
	e.SampleSystem(ctx)
	s, _ := e.SampleSystem(ctx)
	if s.NetRx.OK() || s.NetRx.Reason() != "counter reset" {
		t.Fatalf("net rx = %v, want unavailable: counter reset", s.NetRx)
	}
	near(t, "cpu still fine", s.CPU, 0.1)
}

func TestSuspendIsAGap(t *testing.T) {
	f := &collector.Fake{Frames: []collector.Frame{
		{System: sys(0, 10, 100, 1000)},
		{System: sys(10*time.Minute, 500, 60100, 900000)},
	}}
	e := New(f, Config{})
	ctx := context.Background()
	e.SampleSystem(ctx)
	s, _ := e.SampleSystem(ctx)
	if !s.Gap || s.CPU.OK() || s.NetRx.OK() {
		t.Fatalf("after a 10 minute pause: gap=%v cpu=%v rx=%v, want a gap with no rates", s.Gap, s.CPU, s.NetRx)
	}
}

// procEngine returns an engine whose clock is advanced by the test.
func procEngine(frames []collector.Frame) (*Engine, *time.Time) {
	clock := t0
	e := New(&collector.Fake{Frames: frames, Cmdlines: map[int32]string{1: "/sbin/init", 7: "worker --fast"}}, Config{})
	e.now = func() time.Time { return clock }
	return e, &clock
}

func TestProcessCPUIsFromDeltasNotLifetime(t *testing.T) {
	// A process that idled for an hour (3600s CPU over a long life) then used 1s of CPU in 2s.
	start := t0.Add(-100 * time.Hour).UnixMilli()
	frames := []collector.Frame{
		{Procs: []collector.Proc{{PID: 7, Start: start, CPUTime: 3600, Name: "worker"}}},
		{Procs: []collector.Proc{{PID: 7, Start: start, CPUTime: 3601, Name: "worker"}}},
	}
	e, clock := procEngine(frames)
	ctx := context.Background()
	f := e.c.(*collector.Fake)
	f.System(ctx)
	snap, _ := e.SampleProcs(ctx)
	if snap.Procs[0].CPU.OK() {
		t.Fatal("first scan of an old process has no delta yet: must be unavailable")
	}
	if snap.Procs[0].Cmd != "worker --fast" {
		t.Fatalf("cmd = %q", snap.Procs[0].Cmd)
	}
	*clock = clock.Add(2 * time.Second)
	f.System(ctx)
	snap, _ = e.SampleProcs(ctx)
	near(t, "cpu%", snap.Procs[0].CPU, 50) // 1s of CPU in 2s = 50% of a core; lifetime average would be ~1%
	if f.Calls["Cmdline"] != 1 {
		t.Fatalf("cmdline read %d times, want once per process", f.Calls["Cmdline"])
	}
}

func TestABrandNewProcessNeverBeatsEveryCore(t *testing.T) {
	// Started 1 ms before the scan with 2 s of CPU (start times are coarse): not 200000%.
	e, clock := procEngine([]collector.Frame{
		{Procs: []collector.Proc{{PID: 1, Start: t0.Add(-time.Hour).UnixMilli(), Name: "init"}}},
		{Procs: []collector.Proc{{PID: 9, Start: t0.Add(2*time.Second - time.Millisecond).UnixMilli(), CPUTime: 2, Name: "rustc"}}},
	})
	ctx := context.Background()
	f := e.c.(*collector.Fake)
	f.System(ctx)
	e.SampleProcs(ctx)
	*clock = clock.Add(2 * time.Second)
	f.System(ctx)
	snap, _ := e.SampleProcs(ctx)
	if v, _ := snap.Procs[0].CPU.Get(); v > 100*float64(runtime.NumCPU()) {
		t.Fatalf("new process CPU %.0f%% is more than the machine has", v)
	}
}

func TestReusedPIDIsANewProcess(t *testing.T) {
	old := t0.Add(-time.Hour).UnixMilli()
	frames := []collector.Frame{
		{Procs: []collector.Proc{{PID: 7, Start: old, CPUTime: 500}}},
		// PID 7 exited and was reused by a process started 1s ago that has used 0.5s of CPU.
		{Procs: []collector.Proc{{PID: 7, Start: t0.Add(time.Second).UnixMilli(), CPUTime: 0.5}}},
	}
	e, clock := procEngine(frames)
	ctx := context.Background()
	f := e.c.(*collector.Fake)
	f.System(ctx)
	e.SampleProcs(ctx)
	*clock = clock.Add(2 * time.Second)
	f.System(ctx)
	snap, _ := e.SampleProcs(ctx)
	// Not (0.5-500)/2: the new process gets 0.5s over its own 1s life.
	near(t, "new process cpu%", snap.Procs[0].CPU, 50)
}

func TestLatestIsSafeToRead(t *testing.T) {
	e := New(&collector.Fake{Frames: []collector.Frame{{System: sys(0, 1, 10, 0)}}}, Config{})
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, cancelSub := e.Subscribe(Want{System: true, Procs: true})
	defer cancelSub()
	done := make(chan struct{})
	go func() { e.Run(ctx); close(done) }()
	for ctx.Err() == nil {
		_ = e.LatestSystem()
		_ = e.LatestProcs()
	}
	<-done
}

func TestEachInterfaceGetsItsOwnRate(t *testing.T) {
	a, b := sys(0, 10, 100, 1000), sys(time.Second, 20, 200, 4000)
	a.Ifaces = []collector.Iface{{Name: "wlan0", Rx: 800, Tx: 10}, {Name: "eth0", Rx: 200}}
	b.Ifaces = []collector.Iface{{Name: "wlan0", Rx: 3600, Tx: 50}, {Name: "eth0", Rx: 400}, {Name: "usb0", Rx: 9}}
	e := New(&collector.Fake{Frames: []collector.Frame{{System: a}, {System: b}}}, Config{})
	ctx := context.Background()
	e.SampleSystem(ctx)
	s, _ := e.SampleSystem(ctx)
	near(t, "wlan0 rx", s.Ifaces[0].Rx, 2800)
	near(t, "wlan0 tx", s.Ifaces[0].Tx, 40)
	near(t, "eth0 rx", s.Ifaces[1].Rx, 200)
	if s.Ifaces[2].Name != "usb0" || s.Ifaces[2].Rx.OK() {
		t.Fatalf("a new interface has no rate yet, got %+v", s.Ifaces[2])
	}
}

func TestStateSurvivesHistory(t *testing.T) {
	e := New(&collector.Fake{}, Config{})
	ps := p(3, 3, "stuck", 0)
	ps.State, ps.Threads = collector.StateDiskWait, 1<<20
	e.hist.addSnapshot(snapAt(0, ps))
	got, _ := e.ProcsAt(t0)
	if got.Procs[0].State != collector.StateDiskWait || got.Procs[0].Threads != 1<<20 {
		t.Fatalf("stored %+v", got.Procs[0])
	}
}
