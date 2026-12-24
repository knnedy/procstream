package tui

import (
	"context"
	"flag"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/knnedy/procstream/internal/collector"
	"github.com/knnedy/procstream/internal/demo"
	"github.com/knnedy/procstream/internal/engine"
	"github.com/knnedy/procstream/internal/theme"
)

var update = flag.Bool("update", false, "rewrite the golden screens in testdata/golden")

var fake struct {
	once   sync.Once
	laptop *demo.Laptop
	eng    *engine.Engine
	static collector.Static
}

// demoT0 starts the made-up session at a fixed moment, so every screen is the same each run.
var demoT0 = time.Date(2026, 12, 19, 14, 15, 33, 0, time.UTC)

// playDemo fills an engine with the demo laptop's recorded history.
func playDemo() (*demo.Laptop, *engine.Engine, collector.Static) {
	l := demo.New(demoT0)
	eng := engine.New(l, engine.Config{Now: l.Now})
	l.Prefill(context.Background(), eng)
	static, _ := l.Static(context.Background())
	return l, eng, static
}

// fakeScreen renders the fake laptop at w x h in th after act, with motion off so a frame
// never depends on the wall clock.
func fakeScreen(t *testing.T, w, h int, th theme.Theme, act func(m *Model)) string {
	t.Helper()
	fake.once.Do(func() { fake.laptop, fake.eng, fake.static = playDemo() })
	local, user := time.Local, userName
	time.Local, userName = time.UTC, "dev"
	t.Cleanup(func() { time.Local, userName = local, user })
	m := New(fake.eng, fake.static, nil, th, Options{NoMotion: true})
	m.useDemo(fake.laptop) // judged as the demo's user, whoever runs the tests
	m.opts.Demo = nil      // but drawn as the normal app: no badge
	m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	m.View() // build rows, as the first frame does
	if act != nil {
		act(m)
		m.dirty = true
	}
	return m.View().Content
}

// TestGoldenScreens pins every size class and overlay to a reviewed screen, as plain text.
// After an intended change: go test ./internal/tui -run Golden -update, then review the diff.
func TestGoldenScreens(t *testing.T) {
	if runtime.GOOS != "linux" { // kill wording, disk labels and ports differ by OS; layout does not
		t.Skip("goldens are Linux screens")
	}
	dark := theme.New(theme.Dark, theme.TrueColor, true)
	cases := []struct {
		name string
		w, h int
		act  func(m *Model)
	}{
		{"deck", 160, 48, nil},
		{"deck", 120, 30, nil}, // smallest wide
		{"deck", 119, 40, nil}, // compact by width
		{"deck", 200, 29, nil}, // compact by height
		{"deck", 80, 24, nil},  // smallest compact
		{"toosmall", 79, 24, nil},
		{"rewind", 160, 48, rewindToChrome},
		{"rewind", 80, 24, rewindToChrome},
		{"compare", 80, 24, func(m *Model) { rewindToChrome(m); press(m, "c") }},
		{"kill", 160, 48, func(m *Model) { pick(m, "firefox"); press(m, "x") }},
		{"killroot", 80, 24, func(m *Model) { pick(m, "containerd"); press(m, "x", "y", "e") }},
		{"service", 120, 30, func(m *Model) { pick(m, "NetworkManager"); press(m, "x") }},
		{"renice", 80, 24, func(m *Model) { pick(m, "containerd"); press(m, "r", "j") }},
		{"help", 160, 48, func(m *Model) { press(m, "?") }},
		{"help", 80, 24, func(m *Model) { press(m, "?") }},
		{"palette", 120, 30, func(m *Model) { press(m, ":"); typeText(m, "so") }},
		{"filter", 160, 48, func(m *Model) {
			press(m, "/")
			typeText(m, "cpu>5 !user:root")
			press(m, "enter")
		}},
		{"tree", 80, 24, func(m *Model) { press(m, "t") }},
		{"details", 80, 24, func(m *Model) { pick(m, "cargo"); press(m, "enter") }},
		{"open", 120, 30, func(m *Model) { pick(m, "firefox"); run(m, m.onKey(keyPress("o"))) }},
		{"slowdowns", 160, 48, func(m *Model) { press(m, "i") }},
		{"slowdowns", 80, 24, func(m *Model) { press(m, "i") }},
		{"demo", 160, 48, func(m *Model) { m.useDemo(fake.laptop); m.opts.Demo = fake.laptop }},
	}
	for _, c := range cases {
		name := c.name + "-" + strconv.Itoa(c.w) + "x" + strconv.Itoa(c.h)
		t.Run(name, func(t *testing.T) {
			got := ansi.Strip(fakeScreen(t, c.w, c.h, dark, c.act))
			path := filepath.Join("testdata", "golden", name+".txt")
			if *update {
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("%v (run with -update to create it)", err)
			}
			if got != string(want) {
				t.Errorf("screen changed; if intended, rerun with -update and review the diff.\n%s", firstDiff(string(want), got))
			}
		})
	}
}

// firstDiff shows the first line that differs, which is usually enough to see what moved.
func firstDiff(want, got string) string {
	w, g := strings.Split(want, "\n"), strings.Split(got, "\n")
	for i := range max(len(w), len(g)) {
		var a, b string
		if i < len(w) {
			a = w[i]
		}
		if i < len(g) {
			b = g[i]
		}
		if a != b {
			return "line " + strconv.Itoa(i+1) + ":\nwant " + a + "\ngot  " + b
		}
	}
	return ""
}

var sgr = regexp.MustCompile(`\x1b\[([0-9;:]*)m`)

// TestColorDepthsDegrade checks the codes each depth emits: 16 colours use only the 16
// basic codes, and no colour uses none (bold, faint and reverse only).
func TestColorDepthsDegrade(t *testing.T) {
	for _, c := range []struct {
		depth theme.Depth
		bad   *regexp.Regexp // a colour code this depth must never send
	}{
		{theme.ANSI16, regexp.MustCompile(`(^|;)[34]8[;:]`)},                         // 256 or truecolour
		{theme.NoColor, regexp.MustCompile(`(^|;)([34][0-79]|9[0-7]|10[0-7])(;|$)`)}, // any colour at all
	} {
		th := theme.New(theme.Dark, c.depth, c.depth != theme.NoColor)
		for _, size := range [][2]int{{160, 48}, {80, 24}} {
			out := fakeScreen(t, size[0], size[1], th, rewindToChrome)
			for _, m := range sgr.FindAllStringSubmatch(out, -1) {
				if c.bad.MatchString(m[1]) {
					t.Fatalf("%v at %dx%d sends %q", c.depth, size[0], size[1], m[0])
				}
			}
		}
	}
}

// TestDemoNeverTouchesThisMachine: in --demo, kill, signal and renice go to the made-up
// laptop, so a demo PID that happens to exist here is never signalled.
func TestDemoNeverTouchesThisMachine(t *testing.T) {
	l, eng, static := playDemo()
	m := New(eng, static, nil, testModel().th, Options{NoMotion: true, Demo: l})
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 48})
	m.View()
	pick(m, "firefox") // the demo user's own: y kills it, whatever this machine's user is
	press(m, "x")
	if strings.Contains(content(m), "type yes") {
		t.Fatal("the demo judges whose a process is as the demo's user")
	}
	press(m, "esc")
	pick(m, "fwupd") // root's, PID 2965: risky, so it asks for a typed yes
	press(m, "x", "y", "e", "s")
	run(m, m.onKey(tea.KeyPressMsg{Code: tea.KeyEnter}))
	pick(m, "pipewire")
	press(m, "K")
	run(m, m.onKey(tea.KeyPressMsg{Code: tea.KeyEnter}))
	press(m, "r")
	run(m, m.onKey(tea.KeyPressMsg{Code: tea.KeyEnter}))
	if ps, _ := l.Processes(context.Background()); slicesHasName(ps, "fwupd") {
		t.Fatal("the demo's kill reaches the demo laptop")
	}
	if !strings.Contains(content(m), "DEMO") || !strings.Contains(content(m), "dev@laptop") {
		t.Fatal("the header says it is the demo, as dev")
	}
}

func slicesHasName(ps []collector.Proc, name string) bool {
	for _, p := range ps {
		if p.Name == name {
			return true
		}
	}
	return false
}
