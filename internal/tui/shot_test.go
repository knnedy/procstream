package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/knnedy/procstream/internal/collector"
	"github.com/knnedy/procstream/internal/engine"
	"github.com/knnedy/procstream/internal/theme"
)

type recording struct {
	Static   collector.Static
	Frames   []collector.Frame
	Cmdlines map[int32]string
}

// replay feeds a recording through a real engine with a clock that follows the samples.
func replay(t *testing.T, path string) (*engine.Engine, collector.Static) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var rec recording
	if err := json.Unmarshal(b, &rec); err != nil {
		t.Fatal(err)
	}
	var clock time.Time
	eng := engine.New(&collector.Fake{Frames: rec.Frames, Cmdlines: rec.Cmdlines},
		engine.Config{Now: func() time.Time { return clock }})
	ctx := context.Background()
	for _, fr := range rec.Frames {
		clock = fr.System.At
		if _, err := eng.SampleSystem(ctx); err != nil {
			t.Fatal(err)
		}
		if fr.Procs != nil {
			eng.SampleProcs(ctx)
		}
	}
	return eng, rec.Static
}

// TestShot renders the deck from a recording into .ansi files for VHS. Opt in:
// PROCSTREAM_SHOT=/path/rec.json PROCSTREAM_SHOT_OUT=/dir go test -run Shot ./internal/tui/
func TestShot(t *testing.T) {
	path := os.Getenv("PROCSTREAM_SHOT")
	if path == "" {
		t.Skip("set PROCSTREAM_SHOT")
	}
	out := os.Getenv("PROCSTREAM_SHOT_OUT")
	eng, static := replay(t, path)
	for _, sz := range [][2]int{{80, 24}, {160, 48}} {
		m := New(eng, static, nil, theme.New(theme.Dark, theme.TrueColor, true), Options{})
		m.Update(tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
		f := filepath.Join(out, fmt.Sprintf("deck-%dx%d.ansi", sz[0], sz[1]))
		if err := os.WriteFile(f, []byte(m.View().Content), 0o600); err != nil {
			t.Fatal(err)
		}
		t.Logf("wrote %s", f)
	}
}
