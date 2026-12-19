package theme

import (
	"bytes"
	"image/color"
	"io"
	"math"
	"os"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

var tokensByName = map[string]token{
	"fg": tFG, "sub": tSub, "muted": tMuted, "faint": tFaint, "track": tTrack, "sel": tSel,
	"border": tBorder, "accent": tAccent, "mem": tMem, "memCache": tMemCache, "net": tNet, "netOut": tNetOut,
	"disk": tDisk, "diskOut": tDiskOut, "time": tTime, "danger": tDanger, "ok": tOK,
}

func field(t Theme, name string) color.Color {
	return reflect.ValueOf(t).FieldByName(map[string]string{
		"fg": "FG", "sub": "Sub", "muted": "Muted", "faint": "Faint", "track": "Track", "sel": "Sel",
		"border": "Border", "accent": "Accent", "mem": "Mem", "memCache": "MemCache", "net": "Net", "netOut": "NetOut",
		"disk": "Disk", "diskOut": "DiskOut", "time": "Time", "danger": "Danger", "ok": "OK",
	}[name]).Interface().(color.Color)
}

var basicNames = map[string]ansi.BasicColor{
	"black": ansi.Black, "red": ansi.Red, "green": ansi.Green, "yellow": ansi.Yellow,
	"blue": ansi.Blue, "magenta": ansi.Magenta, "cyan": ansi.Cyan, "white": ansi.White,
	"bright black": ansi.BrightBlack, "bright blue": ansi.BrightBlue, "bright green": ansi.BrightGreen,
	"bright cyan": ansi.BrightCyan,
}

// TestMatchesDesignTable fails when DESIGN.md and this package disagree.
func TestMatchesDesignTable(t *testing.T) {
	doc, err := os.ReadFile("../../DESIGN.md")
	if err != nil {
		t.Fatal(err)
	}
	dark, light, ansi16 := New(Dark, TrueColor, true), New(Light, TrueColor, true), New(Dark, ANSI16, true)
	seen := 0
	for _, line := range strings.Split(string(doc), "\n") {
		cells := strings.Split(line, "|")
		if len(cells) < 6 || !strings.HasPrefix(strings.TrimSpace(cells[1]), "`") {
			continue
		}
		name := strings.Trim(strings.TrimSpace(cells[1]), "`")
		tk, ok := tokensByName[name]
		if !ok {
			t.Errorf("DESIGN.md has token %q that the theme lacks", name)
			continue
		}
		seen++
		d, l, c16 := strings.TrimSpace(cells[2]), strings.TrimSpace(cells[3]), strings.TrimSpace(cells[4])
		if tk.dark != d || Hex(field(dark, name)) != d {
			t.Errorf("%s dark: theme %s, DESIGN.md %s", name, tk.dark, d)
		}
		if tk.light != l || Hex(field(light, name)) != l {
			t.Errorf("%s light: theme %s, DESIGN.md %s", name, tk.light, l)
		}
		got := field(ansi16, name)
		switch c16 {
		case "default fg", "(none)", "(omitted)", "reverse":
			if !isNone(got) {
				t.Errorf("%s 16-colour: theme %v, DESIGN.md %s", name, got, c16)
			}
		default:
			if want, ok := basicNames[c16]; !ok || got != want {
				t.Errorf("%s 16-colour: theme %v, DESIGN.md %s", name, got, c16)
			}
		}
	}
	if seen != len(tokensByName) {
		t.Errorf("DESIGN.md table has %d tokens, theme has %d", seen, len(tokensByName))
	}
	for _, stops := range [][]string{cpuStops, cpuStopsLight} {
		if !strings.Contains(string(doc), strings.Join(stops, " → ")) {
			t.Errorf("gradient %v is not in DESIGN.md", stops)
		}
	}
}

func luminance(c color.Color) float64 {
	r, g, b, _ := c.RGBA()
	lin := func(v uint32) float64 {
		s := float64(v>>8) / 255
		if s <= 0.03928 {
			return s / 12.92
		}
		return math.Pow((s+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(r) + 0.7152*lin(g) + 0.0722*lin(b)
}

func contrast(a, b color.Color) float64 {
	la, lb := luminance(a), luminance(b)
	return (max(la, lb) + 0.05) / (min(la, lb) + 0.05)
}

func TestTextIsReadable(t *testing.T) {
	for _, m := range []Mode{Dark, Light} {
		th := New(m, TrueColor, true)
		for name, min := range map[string]float64{"fg": 7, "sub": 4.5, "muted": 3, "accent": 3, "time": 3, "danger": 3} {
			if c := contrast(field(th, name), th.Bg); c < min {
				t.Errorf("mode %d %s contrast %.2f, want at least %.1f", m, name, c, min)
			}
		}
	}
}

func TestSixteenColoursKeepMeaningsApart(t *testing.T) {
	th := New(Dark, ANSI16, true)
	seen := map[color.Color]string{}
	for _, n := range []string{"accent", "mem", "net", "netOut", "disk", "diskOut", "time", "danger", "ok"} {
		c := field(th, n)
		if other, dup := seen[c]; dup {
			t.Errorf("%s and %s share a colour in 16-colour mode", n, other)
		}
		seen[c] = n
	}
	if !th.SelReverse {
		t.Error("16-colour selection must use reverse video")
	}
}

func TestDimMovesTowardBackground(t *testing.T) {
	th := New(Dark, TrueColor, true)
	d := th.Dim(th.Accent)
	if contrast(d, th.Bg) >= contrast(th.Accent, th.Bg) {
		t.Fatalf("dimmed %s is not closer to the background than %s", Hex(d), Hex(th.Accent))
	}
	if Hex(New(Dark, ANSI16, true).Dim(ansi.Cyan)) != Hex(ansi.BrightBlack) {
		t.Fatal("16-colour dim must be bright black")
	}
	if !isNone(New(Dark, NoColor, true).Dim(th.Accent)) {
		t.Fatal("no-colour dim must stay uncoloured")
	}
}

func TestCPUWarmsOnlyNearTheTop(t *testing.T) {
	th := New(Dark, TrueColor, true)
	if Hex(th.CPU(0)) != "#5eead4" || Hex(th.CPU(1)) != "#fb7185" {
		t.Fatalf("ends %s %s", Hex(th.CPU(0)), Hex(th.CPU(1)))
	}
	if Hex(th.CPU(0.6)) != "#7dd3fc" {
		t.Fatalf("60%% load should still be cool sky, got %s", Hex(th.CPU(0.6)))
	}
	if Hex(New(Light, TrueColor, true).CPU(0)) != "#0f8f7e" {
		t.Fatal("light theme must use its own darker gradient")
	}
}

func TestNothingPaintsOverTheTerminalBackground(t *testing.T) {
	for _, th := range []Theme{New(Dark, TrueColor, true), New(Light, ANSI256, true), New(Dark, ANSI16, true)} {
		if !isNone(th.Panel) || !isNone(th.Raised) {
			t.Fatalf("depth %v: panels must not be filled", th.Depth)
		}
	}
	blue := New(Dark, TrueColor, true).WithBackground(lipgloss.Color("#1e2a44"))
	if contrast(blue.Sel, blue.Bg) < 1.05 || contrast(blue.Sel, blue.Bg) > 1.6 {
		t.Fatalf("selection %s on %s must be a gentle tint of the real background", Hex(blue.Sel), Hex(blue.Bg))
	}
	if Hex(blue.Sel) == Hex(New(Dark, TrueColor, true).Sel) {
		t.Fatal("the selection tint must follow the reported background")
	}
}

func TestUnicodeLocale(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	cases := []struct {
		env  map[string]string
		want bool
	}{
		{map[string]string{"LANG": "en_US.UTF-8"}, true},
		{map[string]string{"LANG": "C.utf8"}, true},
		{map[string]string{"LANG": "en_US.UTF-8", "LC_ALL": "C"}, false},
		{map[string]string{"LC_CTYPE": "en_US.ISO-8859-1"}, false},
		{map[string]string{}, true},
	}
	for _, c := range cases {
		if runtime.GOOS == "windows" {
			c.want = true // Windows terminals are UTF-8 whatever the variables say
		}
		if got := UnicodeLocale(env(c.env)); got != c.want {
			t.Errorf("%v: %v, want %v", c.env, got, c.want)
		}
	}
}

func TestParseDepth(t *testing.T) {
	var buf bytes.Buffer // not a terminal
	for in, want := range map[string]Depth{"truecolor": TrueColor, "256": ANSI256, "16": ANSI16, "none": NoColor, "auto": NoColor} {
		got, err := ParseDepth(in, &buf, nil)
		if err != nil || got != want {
			t.Errorf("ParseDepth(%q) = %v %v, want %v", in, got, err, want)
		}
	}
	if _, err := ParseDepth("rainbow", &buf, nil); err == nil {
		t.Error("bad --color must be an error")
	}
	if d := DetectDepth(&buf, []string{"NO_COLOR=1", "COLORTERM=truecolor"}); d != NoColor {
		t.Errorf("NO_COLOR gave %v", d)
	}
}

func TestGlyphsAreOneCellWide(t *testing.T) {
	for _, uni := range []bool{true, false} {
		g := reflect.ValueOf(GlyphsFor(uni))
		for i := 0; i < g.NumField(); i++ {
			var ss []string
			switch v := g.Field(i).Interface().(type) {
			case string:
				ss = []string{v}
			case [8]string:
				ss = v[:]
			case [7]string:
				if uni {
					ss = v[:]
				}
			case [4]string:
				ss = v[:]
			}
			for _, s := range ss {
				if ansi.StringWidth(s) != 1 {
					t.Errorf("unicode=%v %s %q is %d cells", uni, g.Type().Field(i).Name, s, ansi.StringWidth(s))
				}
				if !uni && s[0] > 127 {
					t.Errorf("ASCII set has non-ASCII %s %q", g.Type().Field(i).Name, s)
				}
			}
		}
	}
}

func TestNoColorFollowsTheStandard(t *testing.T) {
	for env, want := range map[string]bool{"NO_COLOR=1": true, "NO_COLOR=0": true, "NO_COLOR=": false, "TERM=xterm": false} {
		if got := NoColorEnv([]string{env}); got != want {
			t.Errorf("%s: %v, want %v (set and not empty means no colour)", env, got, want)
		}
	}
	if d := DetectDepth(io.Discard, []string{"TERM=xterm-256color", "COLORTERM=truecolor", "NO_COLOR=yes"}); d != NoColor {
		t.Errorf("NO_COLOR=yes gives %v", d)
	}
}
