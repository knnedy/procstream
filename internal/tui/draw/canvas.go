// Package draw renders the TUI into a cell grid. Dimming, the rewind cursor and overlays
// work on cells, and output merges runs of one style into a single escape sequence.
package draw

import (
	"image/color"
	"strings"
	"sync"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/clipperhouse/uax29/v2/graphemes"
)

// Attr is a set of text attributes.
type Attr uint8

const (
	Bold Attr = 1 << iota
	Faint
	Reverse
)

// Style is how a cell is drawn. A nil or NoColor colour means the terminal default.
type Style struct {
	FG, BG color.Color
	Attr   Attr
}

// Cell is one terminal cell. A wide grapheme's second cell has Ch == "" (continuation).
type Cell struct {
	Ch string
	Style
}

// Rect is a region of the canvas.
type Rect struct{ X, Y, W, H int }

// Canvas is a fixed-size grid of cells, blank by default.
type Canvas struct {
	W, H  int
	cells []Cell
	rows  []string // each row's rendered text, kept until a write touches the row
	dirty []bool
}

// touch marks rows y0..y1 as changed, so String renders them again.
func (c *Canvas) touch(y0, y1 int) {
	for y := max(0, y0); y <= min(c.H-1, y1); y++ {
		c.dirty[y] = true
	}
}

// New returns a blank w x h canvas.
func New(w, h int) *Canvas {
	c := &Canvas{}
	c.Reset(w, h)
	return c
}

// Reset blanks the canvas at a new size, reusing its memory between frames.
func (c *Canvas) Reset(w, h int) {
	c.W, c.H = max(0, w), max(0, h)
	if n := c.W * c.H; cap(c.cells) >= n {
		c.cells = c.cells[:n]
	} else {
		c.cells = make([]Cell, n)
	}
	if len(c.rows) != c.H {
		c.rows, c.dirty = make([]string, c.H), make([]bool, c.H)
	}
	c.touch(0, c.H-1)
	for i := range c.cells {
		c.cells[i] = Cell{Ch: " "}
	}
}

func (c *Canvas) in(x, y int) bool { return x >= 0 && y >= 0 && x < c.W && y < c.H }

// At returns the cell at x, y; outside the canvas it returns a blank cell.
func (c *Canvas) At(x, y int) Cell {
	if !c.in(x, y) {
		return Cell{Ch: " "}
	}
	return c.cells[y*c.W+x]
}

// Set writes one single-width cell; writes outside the canvas are dropped.
// A style with no background keeps the cell's, so text and charts sit on panels.
func (c *Canvas) Set(x, y int, ch string, st Style) {
	if !c.in(x, y) {
		return
	}
	c.clearWide(x, y)
	i := y*c.W + x
	if NoneColor(st.BG) {
		st.BG = c.cells[i].BG
	}
	c.cells[i] = Cell{Ch: ch, Style: st}
	c.dirty[y] = true
}

// clearWide blanks the other half of a wide grapheme about to be overwritten.
func (c *Canvas) clearWide(x, y int) {
	i := y*c.W + x
	if c.cells[i].Ch == "" && x > 0 {
		c.cells[i-1].Ch = " "
	}
	if x+1 < c.W && c.cells[i+1].Ch == "" {
		c.cells[i+1].Ch = " "
	}
}

// Text writes s from x within width w and returns the cells used. Text wider than w
// is cut and ends in ellipsis (when ellipsis is not empty).
func (c *Canvas) Text(x, y, w int, s string, st Style, ellipsis string) int {
	if w <= 0 || y < 0 || y >= c.H {
		return 0
	}
	cut := ansi.StringWidth(s) > w
	limit := w
	if cut && ellipsis != "" {
		limit = w - 1
	}
	used := 0
	it := graphemes.FromString(s)
	for it.Next() {
		g := it.Value()
		gw := ansi.StringWidth(g)
		if gw == 0 {
			continue
		}
		if used+gw > limit {
			break
		}
		c.Set(x+used, y, g, st)
		if gw == 2 && c.in(x+used+1, y) {
			c.clearWide(x+used+1, y)
			c.cells[y*c.W+x+used+1] = Cell{Ch: "", Style: c.cells[y*c.W+x+used].Style}
		}
		used += gw
	}
	if cut && ellipsis != "" {
		c.Set(x+used, y, ellipsis, st)
		used++
	}
	return used
}

// TextRight writes s so it ends at x+w.
func (c *Canvas) TextRight(x, y, w int, s string, st Style, ellipsis string) {
	sw := min(ansi.StringWidth(s), w)
	c.Text(x+w-sw, y, sw, s, st, ellipsis)
}

// Fill paints every cell in r with ch and st.
// Clear blanks r to the terminal's own background, for an overlay drawn over the screen.
func (c *Canvas) Clear(r Rect) {
	c.touch(r.Y, r.Y+r.H-1)
	for y := max(0, r.Y); y < min(c.H, r.Y+r.H); y++ {
		for x := max(0, r.X); x < min(c.W, r.X+r.W); x++ {
			c.cells[y*c.W+x] = Cell{Ch: " "}
		}
	}
}

func (c *Canvas) Fill(r Rect, ch string, st Style) {
	for y := r.Y; y < r.Y+r.H; y++ {
		for x := r.X; x < r.X+r.W; x++ {
			c.Set(x, y, ch, st)
		}
	}
}

// Map changes the style of every cell in r, keeping glyphs.
func (c *Canvas) Map(r Rect, f func(Style) Style) {
	c.touch(r.Y, r.Y+r.H-1)
	for y := max(0, r.Y); y < min(c.H, r.Y+r.H); y++ {
		for x := max(0, r.X); x < min(c.W, r.X+r.W); x++ {
			i := y*c.W + x
			c.cells[i].Style = f(c.cells[i].Style)
		}
	}
}

// Draw copies src onto c with its top-left at x, y.
func (c *Canvas) Draw(x, y int, src *Canvas) {
	c.touch(y, y+src.H-1)
	for sy := 0; sy < src.H; sy++ {
		for sx := 0; sx < src.W; sx++ {
			if c.in(x+sx, y+sy) {
				c.cells[(y+sy)*c.W+x+sx] = src.cells[sy*src.W+sx]
			}
		}
	}
}

// Plain returns the glyphs only, one line per row, for tests and goldens.
func (c *Canvas) Plain() string {
	var b strings.Builder
	for y := 0; y < c.H; y++ {
		for x := 0; x < c.W; x++ {
			b.WriteString(c.cells[y*c.W+x].Ch)
		}
		if y < c.H-1 {
			b.WriteByte('\n')
		}
	}
	return b.String()
}

// String renders the canvas with ANSI styles, merging runs that share a style. Rows no
// write touched since the last call are reused, so a motion frame renders only its rows.
func (c *Canvas) String() string {
	n := c.H
	for y := 0; y < c.H; y++ {
		if c.dirty[y] {
			c.rows[y], c.dirty[y] = c.row(y), false
		}
		n += len(c.rows[y])
	}
	var b strings.Builder
	b.Grow(n)
	for y, r := range c.rows {
		b.WriteString(r)
		if y < c.H-1 {
			b.WriteByte('\n')
		}
	}
	return b.String()
}

func (c *Canvas) row(y int) string {
	var b strings.Builder
	b.Grow(c.W * 2)
	cur, styled := Style{}, false
	for x := 0; x < c.W; x++ {
		cell := c.cells[y*c.W+x]
		if cell.Ch == "" {
			continue
		}
		if !sameStyle(cell.Style, cur) {
			if styled {
				b.WriteString(ansi.ResetStyle)
			}
			styled = !isPlain(cell.Style)
			if styled {
				b.WriteString(sgr(cell.Style))
			}
			cur = cell.Style
		}
		b.WriteString(cell.Ch)
	}
	if styled {
		b.WriteString(ansi.ResetStyle)
	}
	return b.String()
}

// NoneColor reports whether c means "terminal default".
func NoneColor(c color.Color) bool {
	_, ok := c.(lipgloss.NoColor)
	return c == nil || ok
}

func isPlain(s Style) bool { return NoneColor(s.FG) && NoneColor(s.BG) && s.Attr == 0 }

func sameColor(a, b color.Color) bool {
	if NoneColor(a) || NoneColor(b) {
		return NoneColor(a) == NoneColor(b)
	}
	ar, ag, ab, aa := a.RGBA()
	br, bg, bb, ba := b.RGBA()
	_, abasic := a.(ansi.BasicColor)
	_, bbasic := b.(ansi.BasicColor)
	return ar == br && ag == bg && ab == bb && aa == ba && abasic == bbasic
}

func sameStyle(a, b Style) bool {
	return a.Attr == b.Attr && colorKey(a.FG) == colorKey(b.FG) && colorKey(a.BG) == colorKey(b.BG)
}

// styleKey packs a style into a comparable key for the escape-sequence cache.
type styleKey struct {
	fg, bg uint32
	attr   Attr
}

func colorKey(c color.Color) uint32 {
	if NoneColor(c) {
		return 0
	}
	if b, ok := c.(ansi.BasicColor); ok {
		return 1<<30 | uint32(b)
	}
	r, g, b, _ := c.RGBA()
	return 1<<31 | (r>>8)<<16 | (g>>8)<<8 | b>>8
}

var (
	sgrMu    sync.Mutex
	sgrCache = map[styleKey]string{}
)

// sgr returns the escape sequence for s, cached: a frame reuses a few dozen styles.
func sgr(s Style) string {
	k := styleKey{colorKey(s.FG), colorKey(s.BG), s.Attr}
	sgrMu.Lock()
	defer sgrMu.Unlock()
	if v, ok := sgrCache[k]; ok {
		return v
	}
	if len(sgrCache) > 4096 {
		clear(sgrCache)
	}
	v := buildSGR(s)
	sgrCache[k] = v
	return v
}

func buildSGR(s Style) string {
	st := ansi.Style{}
	if s.Attr&Bold != 0 {
		st = st.Bold()
	}
	if s.Attr&Faint != 0 {
		st = st.Faint()
	}
	if s.Attr&Reverse != 0 {
		st = st.Reverse(true)
	}
	if !NoneColor(s.FG) {
		st = st.ForegroundColor(s.FG)
	}
	if !NoneColor(s.BG) {
		st = st.BackgroundColor(s.BG)
	}
	return st.String()
}
