package draw

import (
	"image/color"
	"math"

	"github.com/knnedy/procstream/internal/theme"
)

// tail aligns data to width w: the newest sample sits at the right edge.
func tail(data []float64, w int) (vals []float64, pad int) {
	if len(data) > w {
		data = data[len(data)-w:]
	}
	return data, w - len(data)
}

func clamp01(v float64) float64 { return math.Max(0, math.Min(1, v)) }

// level is how many eighths of a cell a value fills at fromBottom rows above the base.
func level(v float64, rows, fromBottom int, floor float64) int {
	lv := int(math.Round(clamp01(v)*float64(rows*8))) - fromBottom*8
	if fromBottom == 0 && lv <= 0 && v > floor {
		lv = 1 // a non-zero value always shows a sliver
	}
	return max(0, min(8, lv))
}

// Area draws values in [0,1] as a filled chart rising from the bottom of r.
// colorAt gives each row its colour, so height reads hotter; NaN leaves a gap.
func Area(c *Canvas, r Rect, data []float64, g theme.Glyphs, colorAt func(row, rows int) color.Color) {
	vals, pad := tail(data, r.W)
	for row := 0; row < r.H; row++ {
		st := Style{FG: colorAt(row, r.H)}
		for i, v := range vals {
			if math.IsNaN(v) {
				continue
			}
			if lv := level(v, r.H, r.H-1-row, 0.005); lv > 0 {
				c.Set(r.X+pad+i, r.Y+row, g.Eighths[lv-1], st)
			}
		}
	}
}

// Down draws values hanging from the top of r (upload, disk write). Reverse video
// paints the top part of a cell, so it works on any background.
func Down(c *Canvas, r Rect, data []float64, g theme.Glyphs, col color.Color) {
	vals, pad := tail(data, r.W)
	for row := 0; row < r.H; row++ {
		for i, v := range vals {
			if math.IsNaN(v) {
				continue
			}
			lv := level(v, r.H, row, 0.01)
			x, y := r.X+pad+i, r.Y+row
			switch {
			case lv == 0:
			case lv == 8:
				c.Set(x, y, g.Eighths[7], Style{FG: col})
			case !g.Unicode:
				if lv >= 4 {
					c.Set(x, y, g.Eighths[7], Style{FG: col})
				} else {
					c.Set(x, y, "'", Style{FG: col})
				}
			default:
				c.Set(x, y, g.Eighths[7-lv], Style{FG: col, Attr: Reverse})
			}
		}
	}
}

// Stacked draws lo solid with total (lo plus cache) above it in a second colour.
// The boundary cell carries both: fg is used, bg is cache.
func Stacked(c *Canvas, r Rect, lo, total []float64, g theme.Glyphs, cLo, cHi color.Color) {
	lv, pad := tail(lo, r.W)
	tv, _ := tail(total, r.W)
	for row := 0; row < r.H; row++ {
		fb := r.H - 1 - row
		for i := range lv {
			if i >= len(tv) || math.IsNaN(lv[i]) {
				continue
			}
			a := level(lv[i], r.H, fb, 0.005)
			t := a
			if !math.IsNaN(tv[i]) && !NoneColor(cHi) {
				t = max(a, level(tv[i], r.H, fb, 0.005))
			}
			x, y := r.X+pad+i, r.Y+row
			switch {
			case a == 8:
				c.Set(x, y, g.Eighths[7], Style{FG: cLo})
			case a > 0 && t == 8:
				c.Set(x, y, g.Eighths[a-1], Style{FG: cLo, BG: cHi})
			case a > 0:
				c.Set(x, y, g.Eighths[a-1], Style{FG: cLo})
			case t > 0:
				c.Set(x, y, g.Eighths[t-1], Style{FG: cHi})
			}
		}
	}
}

// heatIdle is the load below which a core draws nothing. It sits above idle jitter
// (5-20% on a quiet machine), which would otherwise draw as random speckle.
const heatIdle = 0.25

// heatSteps are where each of the five load steps sits on the heat ramp. Steps instead
// of a smooth ramp make busy periods read as blocks rather than speckle.
var heatSteps = [5]float64{0.35, 0.5, 0.65, 0.82, 1}

// heatStep returns a core's step, or false when it is idle or has no value.
func heatStep(v float64) (int, bool) {
	if math.IsNaN(v) || v < heatIdle {
		return 0, false
	}
	return min(4, int((v-heatIdle)/((1-heatIdle)/5))), true
}

// Heat draws two cores per row: the top half is core i, the bottom half core i+1.
// Idle cores stay blank. Without colour it shades each cell by the busier core.
func Heat(c *Canvas, r Rect, cores [][]float64, th theme.Theme) {
	g := th.Glyph
	for row := 0; row < r.H && row*2 < len(cores); row++ {
		a, pad := tail(cores[row*2], r.W)
		var b []float64
		if row*2+1 < len(cores) {
			b, _ = tail(cores[row*2+1], r.W)
		}
		for i, va := range a {
			vb := math.NaN()
			if i < len(b) {
				vb = b[i]
			}
			x, y := r.X+pad+i, r.Y+row
			sa, okA := heatStep(va)
			sb, okB := heatStep(vb)
			if th.Depth == theme.NoColor {
				if okA || okB {
					c.Set(x, y, g.Shades[min(3, max(sa, sb)*4/5)], Style{})
				}
				continue
			}
			top, bot := th.Heat(heatSteps[sa]), th.Heat(heatSteps[sb])
			switch {
			case okA && okB:
				c.Set(x, y, g.HalfTop, Style{FG: top, BG: bot})
			case okA:
				c.Set(x, y, g.HalfTop, Style{FG: top})
			case okB:
				c.Set(x, y, g.Eighths[3], Style{FG: bot}) // lower half block
			}
		}
	}
}

func nz(v float64) float64 {
	if math.IsNaN(v) {
		return 0
	}
	return v
}

// Meter draws v in [0,1] as a bar with eighth-cell precision on a track.
func Meter(c *Canvas, x, y, w int, v float64, th theme.Theme, on color.Color) {
	if math.IsNaN(v) {
		c.Text(x, y, w, "n/a", Style{FG: th.Muted}, "")
		return
	}
	g := th.Glyph
	track := Style{BG: th.Track}
	empty := " "
	if NoneColor(th.Track) {
		track, empty = Style{FG: th.Faint}, g.Dot
	}
	eighths := int(math.Round(clamp01(v) * float64(w*8)))
	if !g.Unicode {
		eighths = (eighths + 4) / 8 * 8
	}
	full, rem := eighths/8, eighths%8
	for i := 0; i < w; i++ {
		switch {
		case i < full:
			c.Set(x+i, y, g.Eighths[7], Style{FG: on, BG: track.BG})
		case i == full && rem > 0:
			c.Set(x+i, y, g.Lefts[rem-1], Style{FG: on, BG: track.BG})
		default:
			c.Set(x+i, y, empty, track)
		}
	}
}

// Spark draws values in [0,1] on one row; idle values (under 2%) stay blank.
func Spark(c *Canvas, x, y, w int, data []float64, g theme.Glyphs, colorFor func(v float64) color.Color) {
	vals, pad := tail(data, w)
	for i, v := range vals {
		if math.IsNaN(v) || v < 0.02 {
			continue
		}
		lv := max(1, min(8, int(math.Round(clamp01(v)*8))))
		c.Set(x+pad+i, y, g.Eighths[lv-1], Style{FG: colorFor(v)})
	}
}

// Dim fades r toward the background (after the rewind cursor, behind overlays).
func Dim(c *Canvas, r Rect, th theme.Theme) {
	c.Map(r, func(s Style) Style {
		if th.Depth == theme.NoColor {
			s.Attr = (s.Attr | Faint) &^ Bold
			return s
		}
		if !NoneColor(s.FG) || s.Attr&Reverse != 0 {
			s.FG = th.Dim(s.FG)
		} else {
			s.FG = th.Muted
		}
		if !NoneColor(s.BG) {
			s.BG = th.Dim(s.BG)
		}
		s.Attr &^= Bold
		return s
	})
}
