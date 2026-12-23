// Package theme holds every colour and glyph the TUI draws with. DESIGN.md defines
// the tokens; a test keeps this file and that table in step.
package theme

import (
	"fmt"
	"image/color"
	"io"
	"math"
	"os"
	"runtime"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"
)

// Mode is the terminal background the theme is drawn for.
type Mode int

const (
	Dark Mode = iota
	Light
)

// Depth is how many colours the terminal shows.
type Depth int

const (
	TrueColor Depth = iota
	ANSI256         // truecolour tokens; Bubble Tea maps each to the nearest of 256
	ANSI16          // the explicit 16-colour column from DESIGN.md
	NoColor         // bold, faint and glyphs only
)

// Theme is the resolved palette for one terminal.
type Theme struct {
	Mode  Mode
	Depth Depth
	Glyph Glyphs

	// Bg is the background dimming blends toward; it is never painted.
	Bg color.Color

	FG, Sub, Muted, Faint, Border, Track, Sel color.Color
	Accent, Mem, MemCache, Net, NetOut        color.Color
	Disk, DiskOut, Time, Danger, OK           color.Color

	// Panel and Raised are never painted: panels sit on the terminal's own background,
	// so there is no colour seam between the terminal and ProcStream.
	Panel, Raised color.Color

	// SelReverse means selection is shown with reverse video (16 colours, no colour).
	SelReverse bool

	cpuLUT  []color.Color // gradient precomputed in rampSteps steps
	areaLUT []color.Color // the CPU chart's own, see CPUArea
}

// rampSteps quantises gradients: invisible to the eye, and it bounds the colours a frame uses.
const rampSteps = 64

func lut(stops []string) []color.Color {
	out := make([]color.Color, rampSteps+1)
	for i := range out {
		out[i] = Ramp(float64(i)/rampSteps, stops...)
	}
	return out
}

func lookup(l []color.Color, v float64) color.Color {
	if math.IsNaN(v) || v < 0 {
		v = 0
	}
	return l[int(math.Round(math.Min(1, v)*rampSteps))]
}

var none color.Color = lipgloss.NoColor{}

type token struct{ dark, light string }

// Tokens: the colour table from DESIGN.md. Each metric owns one hue; its second
// direction (upload, write) is a deeper tint of the same hue.
var (
	tFG       = token{"#e6e9ef", "#10131a"}
	tSub      = token{"#a3abbd", "#3d4555"}
	tMuted    = token{"#69728a", "#5d6678"}
	tFaint    = token{"#2c3445", "#c9cfda"}
	tBorder   = token{"#232a38", "#d3d9e3"}
	tTrack    = token{"#222a3a", "#e6e9f0"}
	tSel      = token{"#1b2436", "#dfe8f5"}
	tAccent   = token{"#5eead4", "#0f8f7e"}
	tMem      = token{"#a78bfa", "#6d4fd8"}
	tMemCache = token{"#4c3f8f", "#d9d0fb"}
	tNet      = token{"#7dd3fc", "#0284c7"}
	tNetOut   = token{"#0ea5e9", "#075985"}
	tDisk     = token{"#d9f99d", "#65a30d"}
	tDiskOut  = token{"#84cc16", "#3f6212"}
	tTime     = token{"#fbbf24", "#b45309"}
	tDanger   = token{"#f43f5e", "#e11d48"}
	tOK       = token{"#34d399", "#059669"}

	bgDark  = "#0b0e14"
	bgLight = "#ffffff"

	cpuStops      = []string{"#5eead4", "#66e4e0", "#72dbef", "#7dd3fc", "#fcd34d", "#fb7185"}
	cpuStopsLight = []string{"#0f8f7e", "#0e8794", "#0b7aa8", "#0369a1", "#b45309", "#e11d48"}
)

// Over a reported background, keycaps and the selected row sit this far toward the text.
const trackLift, selLift = 0.10, 0.08

// dimBlend is how far dimmed colours move toward the background.
const dimBlend = 0.62

// New resolves the palette for a background and colour depth.
func New(mode Mode, depth Depth, unicode bool) Theme {
	t := Theme{Mode: mode, Depth: depth, Glyph: GlyphsFor(unicode)}
	switch depth {
	case NoColor:
		t.Bg = none
		t.FG, t.Sub, t.Muted, t.Faint, t.Border, t.Track, t.Sel = none, none, none, none, none, none, none
		t.Accent, t.Mem, t.MemCache, t.Net, t.NetOut = none, none, none, none, none
		t.Disk, t.DiskOut, t.Time, t.Danger, t.OK = none, none, none, none, none
		t.Panel, t.Raised = none, none
		t.SelReverse = true
	case ANSI16:
		t.Bg = ansi.Black
		if mode == Light {
			t.Bg = ansi.BrightWhite
		}
		t.FG, t.Sub = none, none
		t.Muted, t.Faint, t.Border = ansi.BrightBlack, ansi.BrightBlack, ansi.BrightBlack
		t.Track, t.Sel, t.MemCache, t.Panel, t.Raised = none, none, none, none, none
		t.Accent, t.Mem, t.Net, t.NetOut = ansi.Cyan, ansi.Magenta, ansi.Blue, ansi.BrightBlue
		t.Disk, t.DiskOut = ansi.Green, ansi.BrightGreen
		t.Time, t.Danger, t.OK = ansi.Yellow, ansi.Red, ansi.BrightCyan
		t.SelReverse = true
	default:
		pick := func(tk token) color.Color {
			if mode == Light {
				return lipgloss.Color(tk.light)
			}
			return lipgloss.Color(tk.dark)
		}
		t.Bg = lipgloss.Color(bgDark)
		stops := cpuStops
		if mode == Light {
			t.Bg, stops = lipgloss.Color(bgLight), cpuStopsLight
		}
		t.FG, t.Sub, t.Muted, t.Faint = pick(tFG), pick(tSub), pick(tMuted), pick(tFaint)
		t.Border, t.Track, t.Sel = pick(tBorder), pick(tTrack), pick(tSel)
		t.Accent, t.Mem, t.MemCache, t.Net, t.NetOut = pick(tAccent), pick(tMem), pick(tMemCache), pick(tNet), pick(tNetOut)
		t.Disk, t.DiskOut, t.Time, t.Danger, t.OK = pick(tDisk), pick(tDiskOut), pick(tTime), pick(tDanger), pick(tOK)
		t.cpuLUT = lut(stops)
		t.areaLUT = evenRamp(stops[2:]...)
		t.Panel, t.Raised = none, none
	}
	return t
}

// WithBackground fits the few tinted cells (keycaps, selected row) to the terminal's real
// background when it reports one, so they never look pasted on.
func (t Theme) WithBackground(c color.Color) Theme {
	if c != nil && (t.Depth == TrueColor || t.Depth == ANSI256) {
		t.Bg = c
		t.Track, t.Sel = Blend(c, t.FG, trackLift), Blend(c, t.FG, selLift)
	}
	return t
}

// CPU colours a load share in [0,1]: calm mint, warm only near the top.
func (t Theme) CPU(v float64) color.Color {
	switch t.Depth {
	case NoColor:
		return none
	case ANSI16:
		switch {
		case v < 0.5:
			return ansi.Cyan
		case v < 0.75:
			return ansi.BrightBlue
		case v < 0.9:
			return ansi.Magenta
		}
		return ansi.BrightMagenta
	}
	return lookup(t.cpuLUT, v)
}

// Dim fades c toward the background: after the rewind cursor and behind overlays.
func (t Theme) Dim(c color.Color) color.Color {
	switch {
	case t.Depth == NoColor:
		return none
	case t.Depth == ANSI16:
		return ansi.BrightBlack
	case isNone(c):
		return t.Muted
	}
	return Blend(c, t.Bg, dimBlend)
}

func isNone(c color.Color) bool {
	_, ok := c.(lipgloss.NoColor)
	return c == nil || ok
}

// Blend mixes a toward b by f in [0,1].
func Blend(a, b color.Color, f float64) color.Color {
	ar, ag, ab, _ := a.RGBA()
	br, bg, bb, _ := b.RGBA()
	m := func(x, y uint32) uint8 {
		return uint8(math.Round((float64(x>>8) + (float64(y>>8)-float64(x>>8))*f)))
	}
	return color.RGBA{m(ar, br), m(ag, bg), m(ab, bb), 0xff}
}

// Ramp picks a colour along hex stops by v in [0,1].
func Ramp(v float64, stops ...string) color.Color {
	if v <= 0 || math.IsNaN(v) {
		return lipgloss.Color(stops[0])
	}
	if v >= 1 {
		return lipgloss.Color(stops[len(stops)-1])
	}
	seg := v * float64(len(stops)-1)
	i := int(seg)
	return Blend(lipgloss.Color(stops[i]), lipgloss.Color(stops[i+1]), seg-float64(i))
}

// Hex formats c as #rrggbb, for tests and `doctor`.
func Hex(c color.Color) string {
	if isNone(c) {
		return "none"
	}
	r, g, b, _ := c.RGBA()
	return fmt.Sprintf("#%02x%02x%02x", r>>8, g>>8, b>>8)
}

// DetectDepth reads the terminal and NO_COLOR, CLICOLOR and COLORTERM from env.
func DetectDepth(out io.Writer, env []string) Depth {
	if NoColorEnv(env) {
		return NoColor
	}
	switch colorprofile.Detect(out, env) {
	case colorprofile.TrueColor:
		return TrueColor
	case colorprofile.ANSI256:
		return ANSI256
	case colorprofile.ANSI:
		return ANSI16
	}
	return NoColor
}

// NoColorEnv reports NO_COLOR as no-color.org defines it: set and not empty, whatever its value.
func NoColorEnv(env []string) bool {
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, "NO_COLOR="); ok && v != "" {
			return true
		}
	}
	return false
}

// ParseDepth reads --color: auto, truecolor, 256, 16 or none.
func ParseDepth(s string, out io.Writer, env []string) (Depth, error) {
	switch strings.ToLower(s) {
	case "", "auto":
		return DetectDepth(out, env), nil
	case "truecolor", "24bit":
		return TrueColor, nil
	case "256":
		return ANSI256, nil
	case "16":
		return ANSI16, nil
	case "none", "no", "off":
		return NoColor, nil
	}
	return 0, fmt.Errorf("--color %q: use auto, truecolor, 256, 16 or none", s)
}

// UnicodeLocale reports whether box drawing and block glyphs will render. An explicit
// non-UTF-8 locale (C, POSIX, ISO-8859-1) means ASCII; Windows terminals are UTF-8.
func UnicodeLocale(getenv func(string) string) bool {
	if runtime.GOOS == "windows" {
		return true
	}
	for _, k := range []string{"LC_ALL", "LC_CTYPE", "LANG"} {
		if v := getenv(k); v != "" {
			v = strings.ToLower(v)
			return strings.Contains(v, "utf-8") || strings.Contains(v, "utf8")
		}
	}
	return true // unset: modern terminals default to UTF-8
}

// Detect resolves the theme for stdout with the --color flag value.
func Detect(mode Mode, colorFlag string) (Theme, error) {
	d, err := ParseDepth(colorFlag, os.Stdout, os.Environ())
	if err != nil {
		return Theme{}, err
	}
	return New(mode, d, UnicodeLocale(os.Getenv)), nil
}

func (d Depth) String() string {
	switch d {
	case TrueColor:
		return "truecolor"
	case ANSI256:
		return "256 colours"
	case ANSI16:
		return "16 colours"
	}
	return "no colour"
}
