package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"image/color"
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
	return play(t, rec)
}

// play runs a recording through a real engine with a clock that follows the samples.
func play(t *testing.T, rec recording) (*engine.Engine, collector.Static) {
	t.Helper()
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
// PROCSTREAM_SHOT=/path/rec.json (or fake) PROCSTREAM_SHOT_OUT=/dir go test -run Shot ./internal/tui/
// pick selects the first row named name.
func pick(m *Model, name string) {
	m.render()
	for _, r := range m.tbl.rows {
		if r.name == name {
			m.tbl.sel, m.tbl.picked = r.id, true
			return
		}
	}
}

// rewindToChrome puts the cursor 150 s back and selects the chrome renderer that later exits.
func rewindToChrome(m *Model) {
	m.rewindTo(m.eng.LatestSystem().At.Add(-150 * time.Second))
	m.render()
	for _, r := range m.tbl.rows {
		if r.name == "chrome" {
			m.tbl.sel, m.tbl.picked = r.id, true
		}
	}
}

func TestShot(t *testing.T) {
	path := os.Getenv("PROCSTREAM_SHOT")
	if path == "" {
		t.Skip("set PROCSTREAM_SHOT")
	}
	out := os.Getenv("PROCSTREAM_SHOT_OUT")
	if u := os.Getenv("PROCSTREAM_SHOT_USER"); u != "" { // made-up recordings name a made-up user
		userName = u
	}
	var eng *engine.Engine
	var static collector.Static
	if path == "fake" { // the made-up laptop, as the goldens and README use
		eng, static = play(t, fakeLaptop())
		userName = "dev"
	} else {
		eng, static = replay(t, path)
	}
	type shot struct {
		name string
		w, h int
		act  func(m *Model)
		th   *theme.Theme // nil: dark truecolor
	}
	themed := func(t theme.Theme) *theme.Theme { return &t }
	openFirstGroup := func(m *Model) {
		for _, r := range m.tbl.rows {
			if r.group && r.count > 2 {
				m.tbl.sel, m.tbl.picked = r.id, true
				m.toggleOpen(r, false)
				return
			}
		}
	}
	shots := []shot{
		{"deck", 80, 24, nil, nil},
		{"deck", 160, 48, nil, nil},
		{"group", 160, 48, openFirstGroup, nil},
		{"tree", 80, 24, func(m *Model) { press(m, "t") }, nil},
		{"filter", 80, 24, func(m *Model) { press(m, "/", "c", "o", "d", "e") }, nil},
		{"open", 160, 48, func(m *Model) {
			openFirstGroup(m)
			m.refreshRows(m.eng.LatestProcs().Procs, m.eng.LatestProcs().At)
			press(m, "j")
		}, nil},
		{"deck", 150, 37, nil, nil}, // a maximized laptop terminal
		{"rewind", 160, 48, rewindToChrome, nil},
		{"rewind", 80, 24, rewindToChrome, nil},
		{"rewind", 120, 30, rewindToChrome, nil},
		{"kill", 160, 48, func(m *Model) { pick(m, "firefox"); press(m, "x") }, nil},
		{"killroot", 160, 48, func(m *Model) { pick(m, "containerd"); press(m, "x", "y", "e") }, nil},
		{"killtags", 80, 24, func(m *Model) {
			pick(m, "cargo")
			press(m, "space")
			pick(m, "cc")
			press(m, "space")
			pick(m, "Xwayland")
			press(m, "space")
			pick(m, "ld")
			press(m, "space", "x")
		}, nil},
		{"tags", 160, 48, func(m *Model) {
			pick(m, "cargo")
			press(m, "space")
			pick(m, "ld")
			press(m, "space")
		}, nil},
		{"signal", 160, 48, func(m *Model) { pick(m, "firefox"); press(m, "K", "j", "j") }, nil},
		{"renice", 80, 24, func(m *Model) { pick(m, "containerd"); press(m, "r", "j") }, nil},
		{"filterhint", 160, 48, func(m *Model) { press(m, "/") }, nil},
		{"filterq", 160, 48, func(m *Model) {
			press(m, "/")
			for _, r := range "cpu>5 !user:root mem>20m" {
				press(m, string(r))
			}
			press(m, "enter")
		}, nil},
		{"follow", 160, 48, func(m *Model) { pick(m, "pipewire"); press(m, "f") }, nil},
		{"copy", 160, 48, func(m *Model) { pick(m, "cargo"); press(m, "y", "j", "j") }, nil},
		{"open", 120, 30, func(m *Model) { m.inspect = fakeInspect; pick(m, "firefox"); run(m, m.onKey(keyPress("o"))) }, nil},
		{"help", 160, 48, func(m *Model) { press(m, "?") }, nil},
		{"help", 80, 24, func(m *Model) { press(m, "?") }, nil},
		{"palette", 160, 48, func(m *Model) { press(m, ":") }, nil},
		{"palettego", 120, 30, func(m *Model) { press(m, ":"); typeText(m, "go -5m") }, nil},
		{"palette", 80, 24, func(m *Model) { press(m, ":"); typeText(m, "so") }, nil},
		{"service", 160, 48, func(m *Model) { pick(m, "NetworkManager"); press(m, "x") }, nil},
		{"spike", 160, 48, func(m *Model) { press(m, "N", "m", "a", "N") }, nil},
		{"compare", 160, 48, func(m *Model) { rewindToChrome(m); press(m, "c") }, nil},
		{"compare", 80, 24, func(m *Model) { rewindToChrome(m); press(m, "c") }, nil},
		{"details", 80, 24, func(m *Model) {
			for _, r := range m.tbl.rows {
				if !r.group {
					m.tbl.sel, m.tbl.picked = r.id, true
					break
				}
			}
			press(m, "enter")
		}, nil},
		{"light", 150, 37, nil, themed(theme.New(theme.Light, theme.TrueColor, true).WithBackground(color.White))},
		{"c16", 150, 37, nil, themed(theme.New(theme.Dark, theme.ANSI16, true))},
		{"nocolor", 150, 37, nil, themed(theme.New(theme.Dark, theme.NoColor, false))},
		{"open", 120, 40, func(m *Model) {
			openFirstGroup(m)
			m.refreshRows(m.eng.LatestProcs().Procs, m.eng.LatestProcs().At)
			press(m, "j")
		}, nil},
	}
	for _, sh := range shots {
		th := theme.New(theme.Dark, theme.TrueColor, true)
		if sh.th != nil {
			th = *sh.th
		}
		m := New(eng, static, nil, th, Options{})
		m.Update(tea.WindowSizeMsg{Width: sh.w, Height: sh.h})
		m.View() // build rows, as the first frame does
		if sh.act != nil {
			sh.act(m)
			m.dirty = true
		}
		f := filepath.Join(out, fmt.Sprintf("%s-%dx%d.ansi", sh.name, sh.w, sh.h))
		if err := os.WriteFile(f, []byte(m.View().Content), 0o600); err != nil {
			t.Fatal(err)
		}
		t.Logf("wrote %s", f)
	}
}
