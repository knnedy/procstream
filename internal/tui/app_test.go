package tui

import (
	"image/color"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/knnedy/procstream/internal/collector"
	"github.com/knnedy/procstream/internal/engine"
	"github.com/knnedy/procstream/internal/theme"
)

func testModel() *Model {
	eng := engine.New(&collector.Fake{}, engine.Config{})
	ch, _ := eng.Subscribe(engine.Want{System: true})
	return New(eng, collector.Static{Hostname: "void"}, ch, theme.New(theme.Dark, theme.TrueColor, true), Options{})
}

func content(m *Model) string { return ansi.Strip(m.View().Content) }

func TestClassify(t *testing.T) {
	cases := map[[2]int]Size{
		{79, 40}: TooSmall, {120, 23}: TooSmall, {80, 24}: Compact, {119, 50}: Compact,
		{200, 29}: Compact, {120, 30}: Wide, {150, 37}: Wide, {160, 48}: Wide,
	}
	for wh, want := range cases {
		if got := classify(wh[0], wh[1]); got != want {
			t.Errorf("classify(%dx%d) = %v, want %v", wh[0], wh[1], got, want)
		}
	}
}

func TestTooSmallSaysWhatItNeeds(t *testing.T) {
	m := testModel()
	m.Update(tea.WindowSizeMsg{Width: 70, Height: 20})
	out := content(m)
	if !strings.Contains(out, "ProcStream needs 80x24") || !strings.Contains(out, "this is 70x20") {
		t.Fatalf("too-small screen:\n%s", out)
	}
	if lines := strings.Split(out, "\n"); len(lines) != 20 || ansi.StringWidth(lines[0]) != 70 {
		t.Fatalf("frame is %d lines of %d cells, want exactly 20 of 70", len(lines), ansi.StringWidth(lines[0]))
	}
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	if strings.Contains(content(m), "needs") {
		t.Fatal("80x24 is big enough")
	}
}

func TestQuitKeys(t *testing.T) {
	for _, k := range []tea.KeyPressMsg{{Code: 'q', Text: "q"}, {Code: 'c', Mod: tea.ModCtrl}} {
		_, cmd := testModel().Update(k)
		if cmd == nil {
			t.Fatalf("%s did not quit", k)
		}
		if _, ok := cmd().(tea.QuitMsg); !ok {
			t.Fatalf("%s did not quit", k)
		}
	}
}

func TestLightBackgroundSwitchesTheme(t *testing.T) {
	m := testModel()
	m.Update(tea.BackgroundColorMsg{Color: color.RGBA{250, 250, 250, 255}})
	if m.th.Mode != theme.Light {
		t.Fatal("a light terminal background must switch to the light theme")
	}
	forced := testModel()
	forced.opts.Theme, forced.autoTheme = "dark", false
	forced.Update(tea.BackgroundColorMsg{Color: color.RGBA{250, 250, 250, 255}})
	if forced.th.Mode != theme.Dark {
		t.Fatal("--theme dark must win over detection")
	}
}

func TestViewIsCachedUntilSomethingChanges(t *testing.T) {
	m := testModel()
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m.View()
	m.canvas.Reset(1, 1) // if View re-rendered, the frame would now be tiny
	if m.dirty || len(strings.Split(m.View().Content, "\n")) != 24 {
		t.Fatal("View re-rendered with nothing changed")
	}
}

func TestAxisLabelsAreExact(t *testing.T) {
	for d, want := range map[time.Duration]string{30 * time.Second: "30s", time.Minute: "1m", 90 * time.Second: "1m30s", 5 * time.Minute: "5m"} {
		if got := shortDur(d); got != want {
			t.Errorf("shortDur(%v) = %q, want %q", d, got, want)
		}
	}
}

func TestStartOptionsShapeTheList(t *testing.T) {
	eng := engine.New(&collector.Fake{}, engine.Config{})
	ch, _ := eng.Subscribe(engine.Want{System: true})
	m := New(eng, collector.Static{}, ch, theme.New(theme.Dark, theme.TrueColor, true), Options{Sort: "disk", Tree: true, Filter: "cpu>5"})
	if m.tbl.v.sort != byDisk || !m.tbl.v.desc || !m.tbl.v.tree || m.tbl.v.filter != "cpu>5" {
		t.Fatalf("%+v", m.tbl.v)
	}
	m = New(eng, collector.Static{}, ch, theme.New(theme.Dark, theme.TrueColor, true), Options{PIDs: []int32{7, 9}})
	if m.tbl.v.filter != "pid:7,9" || m.tbl.v.group {
		t.Fatalf("--pid shows those processes one row each: %+v", m.tbl.v)
	}
	if err := (Options{Sort: "fast"}).Check(); err == nil {
		t.Error("a bad sort is refused")
	}
}

func TestAChosenThemeBringsItsBackground(t *testing.T) {
	eng := engine.New(&collector.Fake{}, engine.Config{})
	light := New(eng, collector.Static{}, nil, theme.New(theme.Light, theme.TrueColor, true), Options{Theme: "light"})
	if v := light.View(); v.BackgroundColor == nil || v.ForegroundColor == nil {
		t.Fatal("--theme light paints its own background, so a dark terminal cannot hide its text")
	}
	auto := New(eng, collector.Static{}, nil, theme.New(theme.Dark, theme.TrueColor, true), Options{})
	if v := auto.View(); v.BackgroundColor != nil {
		t.Fatal("auto keeps the terminal's own background")
	}
}
