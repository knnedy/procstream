package collector

import (
	"context"
	"encoding/json"
	"os"
	"strconv"
	"testing"
	"time"
)

// Recording is real samples saved for replay: screenshots and layout checks.
// It holds real process names and command lines, so keep it out of the repo.
type Recording struct {
	Static   Static
	Frames   []Frame
	Cmdlines map[int32]string
}

// TestRecord samples this machine once a second, processes every 2 s. Opt in:
// PROCSTREAM_RECORD=/path/rec.json PROCSTREAM_RECORD_SECONDS=150 go test -run Record ./internal/collector/
func TestRecord(t *testing.T) {
	path := os.Getenv("PROCSTREAM_RECORD")
	if path == "" {
		t.Skip("set PROCSTREAM_RECORD")
	}
	secs, _ := strconv.Atoi(os.Getenv("PROCSTREAM_RECORD_SECONDS"))
	if secs <= 0 {
		secs = 150
	}
	ctx := context.Background()
	g := NewGopsutil()
	rec := Recording{Cmdlines: map[int32]string{}}
	rec.Static, _ = g.Static(ctx)
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for i := 0; i < secs; i++ {
		s, err := g.System(ctx)
		if err != nil {
			t.Fatal(err)
		}
		fr := Frame{System: s}
		if i%2 == 0 {
			if fr.Procs, err = g.Processes(ctx); err != nil {
				t.Fatal(err)
			}
			for _, p := range fr.Procs {
				if _, ok := rec.Cmdlines[p.PID]; !ok {
					rec.Cmdlines[p.PID], _ = g.Cmdline(ctx, p.PID)
				}
			}
		}
		rec.Frames = append(rec.Frames, fr)
		<-tick.C
	}
	b, err := json.Marshal(rec)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Logf("recorded %d frames, %d KiB", len(rec.Frames), len(b)>>10)
}
