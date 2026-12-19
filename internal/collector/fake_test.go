package collector

import (
	"context"
	"testing"
	"time"
)

func TestFakeAdvancesOnSystemAndRepeatsLastFrame(t *testing.T) {
	t0 := time.Unix(1000, 0)
	f := &Fake{Frames: []Frame{
		{System: System{At: t0}, Procs: []Proc{{PID: 1}}},
		{System: System{At: t0.Add(time.Second)}, Procs: []Proc{{PID: 1}, {PID: 2}}},
	}}
	ctx := context.Background()
	for i, want := range []struct {
		at    time.Time
		procs int
	}{{t0, 1}, {t0.Add(time.Second), 2}, {t0.Add(time.Second), 2}} {
		s, _ := f.System(ctx)
		p, _ := f.Processes(ctx)
		if !s.At.Equal(want.at) || len(p) != want.procs {
			t.Fatalf("call %d: at %v procs %d, want %v %d", i, s.At, len(p), want.at, want.procs)
		}
	}
	if f.Calls["System"] != 3 || f.Calls["Processes"] != 3 {
		t.Fatalf("calls = %v", f.Calls)
	}
}

func TestProcKeySurvivesPIDReuse(t *testing.T) {
	a := Proc{PID: 42, Start: 100}
	b := Proc{PID: 42, Start: 200}
	if a.Key() == b.Key() {
		t.Fatal("same PID with a different start time must be a different process")
	}
}
