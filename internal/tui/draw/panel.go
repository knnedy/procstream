package draw

import (
	"image/color"
	"math"

	"github.com/charmbracelet/x/ansi"
	"github.com/knnedy/procstream/internal/theme"
)

// Seg is a run of text in one style, for titles and lines built from parts.
type Seg struct {
	Text string
	Style
}

// Segs writes parts from x on row y, stopping at limit, and returns the x after them.
func Segs(c *Canvas, x, y, limit int, parts ...Seg) int {
	for _, p := range parts {
		if x >= limit {
			break
		}
		x += c.Text(x, y, limit-x, p.Text, p.Style, "")
	}
	return x
}

// SegsWidth is how many cells parts take.
func SegsWidth(parts ...Seg) int {
	n := 0
	for _, p := range parts {
		n += ansi.StringWidth(p.Text)
	}
	return n
}

// Panel is a framed surface: fill, border, a title set into the top border at the
// left and optional facts at its right end.
type Panel struct {
	Border, Fill color.Color
	Title, Right []Seg
}

// Draw paints p over r. Rects smaller than 2x2 draw nothing.
func (p Panel) Draw(c *Canvas, r Rect, g theme.Glyphs) {
	if r.W < 2 || r.H < 2 {
		return
	}
	if !NoneColor(p.Fill) {
		for y := r.Y; y < r.Y+r.H; y++ {
			for x := r.X; x < r.X+r.W; x++ {
				c.Set(x, y, " ", Style{BG: p.Fill})
			}
		}
	}
	b := Style{FG: p.Border}
	x1, y1 := r.X+r.W-1, r.Y+r.H-1
	for x := r.X + 1; x < x1; x++ {
		c.Set(x, r.Y, g.H, b)
		c.Set(x, y1, g.H, b)
	}
	for y := r.Y + 1; y < y1; y++ {
		c.Set(r.X, y, g.V, b)
		c.Set(x1, y, g.V, b)
	}
	c.Set(r.X, r.Y, g.TL, b)
	c.Set(x1, r.Y, g.TR, b)
	c.Set(r.X, y1, g.BL, b)
	c.Set(x1, y1, g.BR, b)
	// Title and facts mirror each other: "╭─ title ──── facts ─╮".
	end := x1 - 1
	if len(p.Right) > 0 {
		w := SegsWidth(p.Right...)
		if start := x1 - 2 - w; start > r.X+8 {
			c.Set(start-1, r.Y, " ", Style{})
			Segs(c, start, r.Y, x1-2, p.Right...)
			c.Set(x1-2, r.Y, " ", Style{})
			end = start - 2
		}
	}
	if len(p.Title) > 0 && r.W > 6 {
		c.Set(r.X+2, r.Y, " ", Style{})
		x := Segs(c, r.X+3, r.Y, end, p.Title...)
		c.Set(x, r.Y, " ", Style{})
	}
}

// Inner is the area inside the border.
func (r Rect) Inner() Rect { return Rect{r.X + 1, r.Y + 1, max(0, r.W-2), max(0, r.H-2)} }

// bigFont is a 3x5 pixel font, rows top to bottom; '1' is a lit pixel.
var bigFont = map[rune][5]string{
	'0': {"111", "101", "101", "101", "111"}, '1': {"010", "110", "010", "010", "111"},
	'2': {"111", "001", "111", "100", "111"}, '3': {"111", "001", "111", "001", "111"},
	'4': {"101", "101", "111", "001", "001"}, '5': {"111", "100", "111", "001", "111"},
	'6': {"111", "100", "111", "101", "111"}, '7': {"111", "001", "001", "001", "001"},
	'8': {"111", "101", "111", "101", "111"}, '9': {"111", "101", "111", "001", "111"},
	'.': {"0", "0", "0", "0", "1"}, '-': {"000", "000", "111", "000", "000"},
	' ': {"0", "0", "0", "0", "0"},
}

// BigWidth is how many cells Big takes for s.
func BigWidth(s string) int {
	w := 0
	for _, ch := range s {
		if f, ok := bigFont[ch]; ok {
			w += len(f[0]) + 1
		}
	}
	return max(0, w-1)
}

// Big draws s three rows tall in the pixel font and returns the x after it. Two pixel
// rows share a cell (▀ ▄ █); ASCII uses # for any lit cell.
func Big(c *Canvas, x, y int, s string, fg color.Color, g theme.Glyphs) int {
	st := Style{FG: fg}
	for _, ch := range s {
		f, ok := bigFont[ch]
		if !ok {
			continue
		}
		for col := 0; col < len(f[0]); col++ {
			for row := 0; row < 3; row++ {
				top := f[row*2][col] == '1'
				bot := row*2+1 < 5 && f[row*2+1][col] == '1'
				glyph := " "
				switch {
				case top && bot:
					glyph = g.Eighths[7]
				case top && g.Unicode:
					glyph = g.HalfTop
				case bot && g.Unicode:
					glyph = g.Eighths[3]
				case top || bot:
					glyph = "#"
				}
				if glyph != " " {
					c.Set(x+col, y+row, glyph, st)
				}
			}
		}
		x += len(f[0]) + 1
	}
	return x - 1
}

// Keycap draws a key in bold on the track colour, then its label, and returns the x
// after them plus a two-cell gap. Without a track colour the key is shown in bold.
func Keycap(c *Canvas, x, y, limit int, key, label string, th theme.Theme) int {
	kc := Style{FG: th.FG, BG: th.Track, Attr: Bold}
	if NoneColor(th.Track) {
		kc = Style{Attr: Bold | Reverse}
	}
	x = Segs(c, x, y, limit, Seg{" " + key + " ", kc})
	x = Segs(c, x+1, y, limit, Seg{label, Style{FG: th.Muted}})
	return x + 2
}

// KeycapWidth is the cells Keycap uses for key and label, without the trailing gap.
func KeycapWidth(key, label string) int {
	return ansi.StringWidth(key) + 3 + ansi.StringWidth(label)
}

// VBar draws a vertical bar filling v in [0,1] of r from the bottom, at eighth-cell
// precision. An empty bar leaves a baseline in base so the slot stays visible.
func VBar(c *Canvas, r Rect, v float64, g theme.Glyphs, col, base color.Color) {
	if math.IsNaN(v) {
		v = 0
	}
	units := int(math.Round(clamp01(v) * float64(r.H*8)))
	for row := 0; row < r.H; row++ {
		lv := min(8, max(0, units-row*8))
		y := r.Y + r.H - 1 - row
		for x := r.X; x < r.X+r.W; x++ {
			switch {
			case lv > 0:
				c.Set(x, y, g.Eighths[lv-1], Style{FG: col})
			case row == 0 && units == 0:
				c.Set(x, y, g.Eighths[0], Style{FG: base})
			}
		}
	}
}
