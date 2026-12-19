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

	FG, Sub, Muted, Faint, Track, Sel               color.Color
	Accent, Mem, MemCache, Rx, Tx, Time, Danger, OK color.Color

	// SelReverse means selection is shown with reverse video (16 colours, no colour).
	SelReverse bool

	cpuLUT, heatLUT []color.Color // gradients precomputed in rampSteps steps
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

// Tokens: the colour table from DESIGN.md.
var (
	tFG       = token{"#e8eaf0", "#0f1117"}
	tSub      = token{"#9aa1b2", "#4b5263"}
	tMuted    = token{"#6b7280", "#6b7280"}
	tFaint    = token{"#3a4054", "#c9cdd8"}
	tTrack    = token{"#1c2030", "#e6e8ef"}
	tSel      = token{"#1a2333", "#e3ecf7"}
	tAccent   = token{"#06b6d4", "#0891b2"}
	tMem      = token{"#a78bfa", "#7c3aed"}
	tMemCache = token{"#3b3266", "#ddd6fe"}
	tRx       = token{"#2dd4bf", "#0d9488"}
	tTx       = token{"#818cf8", "#4f46e5"}
	tTime     = token{"#f59e0b", "#b45309"}
	tDanger   = token{"#f87171", "#dc2626"}
	tOK       = token{"#10b981", "#059669"}

	bgDark  = "#0d0f14"
	bgLight = "#ffffff"

	cpuStops  = []string{"#0891b2", "#06b6d4", "#7c83f6", "#c084fc", "#f472b6"}
	heatStops = []string{"#10141d", "#0b3a4a", "#0891b2", "#22d3ee", "#a78bfa", "#f472b6"}
)

// dimBlend is how far dimmed colours move toward the background.
const dimBlend = 0.62

// New resolves the palette for a background and colour depth.
func New(mode Mode, depth Depth, unicode bool) Theme {
	t := Theme{Mode: mode, Depth: depth, Glyph: GlyphsFor(unicode)}
	switch depth {
	case NoColor:
		t.Bg = none
		t.FG, t.Sub, t.Muted, t.Faint, t.Track, t.Sel = none, none, none, none, none, none
		t.Accent, t.Mem, t.MemCache, t.Rx, t.Tx, t.Time, t.Danger, t.OK = none, none, none, none, none, none, none, none
		t.SelReverse = true
	case ANSI16:
		t.Bg = ansi.Black
		if mode == Light {
			t.Bg = ansi.BrightWhite
		}
		t.FG, t.Sub = none, none
		t.Muted, t.Faint = ansi.BrightBlack, ansi.BrightBlack
		t.Track, t.Sel, t.MemCache = none, none, none
		t.Accent, t.Mem, t.Rx, t.Tx = ansi.Cyan, ansi.Magenta, ansi.Green, ansi.Blue
		t.Time, t.Danger, t.OK = ansi.Yellow, ansi.Red, ansi.Green
		t.SelReverse = true
	default:
		pick := func(tk token) color.Color {
			if mode == Light {
				return lipgloss.Color(tk.light)
			}
			return lipgloss.Color(tk.dark)
		}
		t.Bg = lipgloss.Color(bgDark)
		if mode == Light {
			t.Bg = lipgloss.Color(bgLight)
		}
		t.FG, t.Sub, t.Muted, t.Faint, t.Track, t.Sel = pick(tFG), pick(tSub), pick(tMuted), pick(tFaint), pick(tTrack), pick(tSel)
		t.Accent, t.Mem, t.MemCache, t.Rx, t.Tx = pick(tAccent), pick(tMem), pick(tMemCache), pick(tRx), pick(tTx)
		t.Time, t.Danger, t.OK = pick(tTime), pick(tDanger), pick(tOK)
		heat := heatStops
		if mode == Light {
			heat = append([]string{"#eef1f6"}, heatStops[1:]...)
		}
		t.cpuLUT, t.heatLUT = lut(cpuStops), lut(heat)
	}
	return t
}

// WithBackground blends toward the terminal's real background when it reports one.
func (t Theme) WithBackground(c color.Color) Theme {
	if c != nil && (t.Depth == TrueColor || t.Depth == ANSI256) {
		t.Bg = c
	}
	return t
}

// CPU colours a load share in [0,1]: calm cyan, warm only near the top.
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

// Heat colours one core in the heat strip, idle to busy.
func (t Theme) Heat(v float64) color.Color {
	switch t.Depth {
	case NoColor:
		return none
	case ANSI16:
		switch {
		case v < 0.05:
			return ansi.Black
		case v < 0.3:
			return ansi.Blue
		case v < 0.6:
			return ansi.Cyan
		case v < 0.8:
			return ansi.Magenta
		}
		return ansi.BrightMagenta
	}
	return lookup(t.heatLUT, v)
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
