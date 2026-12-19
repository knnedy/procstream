package draw

import (
	"image/color"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/knnedy/procstream/internal/metric"
	"github.com/knnedy/procstream/internal/theme"
)

var (
	dark = theme.New(theme.Dark, theme.TrueColor, true)
	g    = dark.Glyph
	red  = color.RGBA{255, 0, 0, 255}
)

func flat(c color.Color) func(int, int) color.Color { return func(int, int) color.Color { return c } }

func want(t *testing.T, c *Canvas, lines ...string) {
	t.Helper()
	if got := c.Plain(); got != strings.Join(lines, "\n") {
		t.Fatalf("got:\n%s\nwant:\n%s", strings.ReplaceAll(got, " ", "·"), strings.ReplaceAll(strings.Join(lines, "\n"), " ", "·"))
	}
}

func TestTextCutsWithEllipsisAndHandlesWideRunes(t *testing.T) {
	c := New(8, 2)
	c.Text(0, 0, 6, "chromium-browser", Style{}, "…")
	c.Text(0, 1, 5, "日本語", Style{}, "…") // 6 cells wide, 5 available
	want(t, c, "chrom…  ", "日本…   ")
	c.Set(1, 1, "x", Style{}) // overwriting half of 日 blanks the other half
	want(t, c, "chrom…  ", " x本…   ")
}

func TestStringMergesRunsAndResets(t *testing.T) {
	c := New(6, 1)
	c.Text(0, 0, 3, "abc", Style{FG: red}, "")
	c.Text(3, 0, 3, "def", Style{}, "")
	out := c.String()
	if n := strings.Count(out, "\x1b["); n != 2 { // one style, one reset
		t.Fatalf("%d escape sequences in %q", n, out)
	}
	if ansi.Strip(out) != "abcdef" {
		t.Fatalf("stripped %q", ansi.Strip(out))
	}
	if strings.Contains(New(3, 1).String(), "\x1b") {
		t.Fatal("a blank canvas must have no escapes")
	}
}

func TestAreaFillsFromBottomWithGapsAndSlivers(t *testing.T) {
	c := New(6, 2)
	Area(c, Rect{0, 0, 6, 2}, []float64{0, 0.01, 0.5, math.NaN(), 1}, g, flat(red))
	// One column of padding on the left: 5 samples in 6 cells.
	want(t, c,
		"     █",
		"  ▁█ █")
}

func TestDownHangsFromTheTop(t *testing.T) {
	c := New(2, 2)
	Down(c, Rect{0, 0, 2, 2}, []float64{1, 0.25}, g, red)
	want(t, c, "█▄", "█ ")
	if c.At(1, 0).Attr&Reverse == 0 {
		t.Fatal("partial downward cell must use reverse video")
	}
}

func TestStackedBoundaryCarriesBothColours(t *testing.T) {
	c := New(1, 2)
	blue := color.RGBA{0, 0, 255, 255}
	Stacked(c, Rect{0, 0, 1, 2}, []float64{0.25}, []float64{0.75}, g, red, blue)
	want(t, c, "▄", "▄")
	b := c.At(0, 1) // used fills half of the bottom cell, cache fills the rest
	if !sameColor(b.FG, red) || !sameColor(b.BG, blue) {
		t.Fatalf("boundary = %+v", b.Style)
	}
	if top := c.At(0, 0); !sameColor(top.FG, blue) {
		t.Fatalf("top = %+v, want cache colour", top.Style)
	}
}

func TestHeatTwoCoresPerRowWithIdleBlank(t *testing.T) {
	c := New(4, 2)
	// Columns: both idle, top busy only, bottom busy only, both busy. Third core on row 2.
	Heat(c, Rect{0, 0, 4, 2}, [][]float64{{0.05, 1, 0.02, 0.5}, {0.08, 0.03, 0.9, 0.3}, {0, 0, 0.5, math.NaN()}}, dark)
	want(t, c, " ▀▄▀", "  ▀ ")
	if !sameColor(c.At(1, 0).FG, dark.Heat(1)) || !NoneColor(c.At(1, 0).BG) {
		t.Fatal("top busy, bottom idle: top half coloured, no background")
	}
	if !sameColor(c.At(3, 0).FG, dark.Heat(heatSteps[1])) || !sameColor(c.At(3, 0).BG, dark.Heat(heatSteps[0])) {
		t.Fatal("both busy: fg is the even core's step, bg the odd core's")
	}
	if a, b := c.At(3, 0).FG, dark.Heat(0.52); sameColor(a, b) {
		t.Fatal("colours come in steps, not a smooth ramp")
	}
	mono := theme.New(theme.Dark, theme.NoColor, true)
	c = New(2, 1)
	Heat(c, Rect{0, 0, 2, 1}, [][]float64{{0.05, 0.3}, {0.02, 0.95}}, mono)
	want(t, c, " █") // shaded by the busier core of the pair; idle stays blank
}

func TestHeatSteps(t *testing.T) {
	for v, want := range map[float64]int{0.25: 0, 0.39: 0, 0.41: 1, 0.6: 2, 0.75: 3, 0.9: 4, 1: 4} {
		if got, ok := heatStep(v); !ok || got != want {
			t.Errorf("heatStep(%v) = %d %v, want %d", v, got, ok, want)
		}
	}
	if _, ok := heatStep(0.24); ok {
		t.Error("under 25% is idle")
	}
}

func TestMeterHasEighthPrecisionOnATrack(t *testing.T) {
	c := New(4, 1)
	Meter(c, 0, 0, 4, 0.53, dark, red) // 17 eighths: 2 full cells and one eighth
	want(t, c, "██▏ ")
	if !sameColor(c.At(3, 0).BG, dark.Track) {
		t.Fatal("empty part must be drawn on the track colour")
	}
	c = New(4, 1)
	Meter(c, 0, 0, 4, math.NaN(), dark, red)
	want(t, c, "n/a ")
	ascii := theme.New(theme.Dark, theme.ANSI16, false)
	c = New(4, 1)
	Meter(c, 0, 0, 4, 0.53, ascii, red) // no partial cells, no track colour in 16
	want(t, c, "##--")
}

func TestSparkLeavesIdleBlank(t *testing.T) {
	c := New(4, 1)
	Spark(c, 0, 0, 4, []float64{0.01, 0.5, 1}, g, func(float64) color.Color { return red })
	want(t, c, "  ▄█")
}

func TestDim(t *testing.T) {
	c := New(2, 1)
	c.Set(0, 0, "a", Style{FG: dark.Accent, Attr: Bold})
	c.Set(1, 0, "b", Style{})
	Dim(c, Rect{0, 0, 2, 1}, dark)
	if theme.Hex(c.At(0, 0).FG) != theme.Hex(dark.Dim(dark.Accent)) || c.At(0, 0).Attr&Bold != 0 {
		t.Fatalf("dimmed = %+v", c.At(0, 0).Style)
	}
	if !sameColor(c.At(1, 0).FG, dark.Muted) {
		t.Fatal("default-coloured text dims to muted")
	}
	mono := theme.New(theme.Dark, theme.NoColor, true)
	Dim(c, Rect{0, 0, 2, 1}, mono)
	if c.At(0, 0).Attr&Faint == 0 {
		t.Fatal("without colour, dimming is the faint attribute")
	}
}

func TestFormat(t *testing.T) {
	cases := map[string]string{
		Bytes(512): "512 B", Bytes(1536): "1.5 KiB", Bytes(12 << 20): "12 MiB",
		Bytes(9.96 * (1 << 30)): "10 GiB", Bytes(1000 * 1024): "1.0 MiB", Bytes(math.NaN()): "n/a",
		Rate(metric.Of(2048)): "2.0 KiB/s", Rate(metric.Unavailable("x")): "n/a",
		Percent(metric.Of(0.042)): "4.2%", Percent(metric.Of(0.42)): "42%",
		CorePercent(metric.Of(250)): "250%",
		Ago(400 * time.Millisecond): "now", Ago(12 * time.Second): "12s ago",
		Ago(72 * time.Second): "1m12s ago", Ago(5 * time.Minute): "5m ago",
		Uptime(76 * time.Hour): "3d 4h", Uptime(312 * time.Minute): "5h 12m", Uptime(9 * time.Minute): "9m",
	}
	for got, want := range cases {
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

func BenchmarkFullFrame(b *testing.B) {
	data := make([]float64, 160)
	for i := range data {
		data[i] = 0.5 + 0.5*math.Sin(float64(i)/7)
	}
	cores := [][]float64{data, data, data, data, data, data, data, data}
	c := New(160, 48)
	for b.Loop() {
		c.Reset(160, 48)
		Area(c, Rect{12, 2, 148, 6}, data, g, func(row, rows int) color.Color { return dark.CPU(1 - float64(row)/float64(rows)) })
		Heat(c, Rect{12, 8, 148, 4}, cores, dark)
		Stacked(c, Rect{12, 12, 148, 3}, data, data, g, dark.Mem, dark.MemCache)
		Area(c, Rect{12, 15, 148, 2}, data, g, flat(dark.Rx))
		Down(c, Rect{12, 17, 148, 2}, data, g, dark.Tx)
		for y := 20; y < 47; y++ {
			c.Text(0, y, 160, "  12345  chromium-browser   kenny   4.2%  512 MiB  ▁▂▃▄▅▆▇█", Style{FG: dark.FG}, "…")
		}
		Dim(c, Rect{100, 2, 60, 18}, dark)
		_ = c.String()
	}
}
