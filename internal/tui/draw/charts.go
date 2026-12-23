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

// AreaSmooth is Area with two colours a row: full cells are ▀ with the top half's colour in
// front and the bottom half's behind. colorAt gets the height, 0 to 1.
func AreaSmooth(c *Canvas, r Rect, data []float64, g theme.Glyphs, colorAt func(h float64) color.Color) {
	vals, pad := tail(data, r.W)
	h := float64(r.H)
	for i, v := range vals {
		if math.IsNaN(v) {
			continue
		}
		for row := r.H - 1; row >= 0; row-- {
			lv := level(v, r.H, r.H-1-row, 0.005)
			if lv == 0 {
				break
			}
			base := float64(r.H-1-row) / h // height of the cell's bottom edge
			low := colorAt(base + 0.25/h)
			switch {
			case lv == 8:
				c.Set(r.X+pad+i, r.Y+row, g.HalfTop, Style{FG: colorAt(base + 0.75/h), BG: low})
			case lv > 4:
				c.Set(r.X+pad+i, r.Y+row, g.Eighths[lv-1], Style{FG: colorAt(base + 0.5/h)})
			default: // only the bottom half shows
				c.Set(r.X+pad+i, r.Y+row, g.Eighths[lv-1], Style{FG: low})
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
