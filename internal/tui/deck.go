package tui

import (
	"fmt"
	"image/color"
	"math"
	"os/user"
	"sort"
	"strings"
	"time"

	"github.com/knnedy/procstream/internal/engine"
	"github.com/knnedy/procstream/internal/metric"
	"github.com/knnedy/procstream/internal/tui/draw"
)

// step is the time one chart column covers: one system sample.
const step = time.Second

// Notable events: a process that reached this much CPU or memory while we watched it.
const (
	notableCPU = 10.0
	notableRSS = 256 << 20
)

// layout is where the deck's columns go for one terminal size.
type layout struct {
	size Size
	gut  int // gutter width
	x0   int // first chart column
	tw   int // chart width
}

func newLayout(w, h int) layout {
	l := layout{size: classify(w, h), gut: 10}
	if l.size == Wide {
		l.gut = 14
	}
	l.x0 = l.gut + 3
	l.tw = max(1, w-l.x0-1)
	return l
}

// seg is one styled piece of a line.
type seg struct {
	text string
	st   draw.Style
}

// line draws segments from x and returns the x after the last one.
func (m *Model) line(c *draw.Canvas, x, y, w int, segs ...seg) int {
	end := x + w
	for _, s := range segs {
		if x >= end {
			break
		}
		x += c.Text(x, y, end-x, s.text, s.st, m.th.Glyph.Ellipsis)
	}
	return x
}

func width(segs ...seg) int {
	n := 0
	for _, s := range segs {
		n += len([]rune(s.text))
	}
	return n
}

func (m *Model) st(c color.Color) draw.Style   { return draw.Style{FG: c} }
func (m *Model) bold(c color.Color) draw.Style { return draw.Style{FG: c, Attr: draw.Bold} }
func (m *Model) sep() seg                      { return seg{" " + m.th.Glyph.Dot + " ", m.st(m.th.Faint)} }
func (m *Model) key(k, label string) []seg {
	return []seg{{k, m.st(m.th.Accent)}, {" " + label, m.st(m.th.Muted)}}
}
func warming(v metric.Value) bool { return !v.OK() && v.Reason() == "warming up" }
func or(v metric.Value, f func(metric.Value) string) string {
	if warming(v) {
		return "…"
	}
	return f(v)
}

// series maps samples to chart columns by timestamp; a column with no sample is NaN (a gap).
func series(hist []engine.SystemSample, tw int, now time.Time, f func(engine.SystemSample) metric.Value) []float64 {
	out := make([]float64, tw)
	for i := range out {
		out[i] = math.NaN()
	}
	for _, s := range hist {
		col := tw - 1 - int(math.Round(float64(now.Sub(s.At))/float64(step)))
		if col < 0 || col >= tw {
			continue
		}
		if v, ok := f(s).Get(); ok {
			out[col] = v
		}
	}
	return out
}

func peak(vals ...[]float64) float64 {
	p := 0.0
	for _, vs := range vals {
		for _, v := range vs {
			if !math.IsNaN(v) {
				p = math.Max(p, v)
			}
		}
	}
	return p
}

func scale(vals []float64, by float64) []float64 {
	out := make([]float64, len(vals))
	for i, v := range vals {
		out[i] = v / by
	}
	return out
}

func share(a, b metric.Value) metric.Value {
	x, ok1 := a.Get()
	y, ok2 := b.Get()
	if !ok1 || !ok2 || y <= 0 {
		return metric.Unavailable("no total")
	}
	return metric.Of(x / y)
}

// lane is one chart with its gutter.
type lane struct {
	rows   int
	gutter [][]seg
	draw   func(r draw.Rect)
}

func (m *Model) drawDeck(c *draw.Canvas) {
	l := newLayout(m.w, m.h)
	sys := m.eng.LatestSystem()
	now := sys.At
	hist := m.eng.SystemHistory(now.Add(-time.Duration(l.tw)*step), now)

	y := 0
	m.drawHeader(c, l, sys)
	y++
	m.drawModeRule(c, y)
	y++
	for i, ln := range m.lanes(l, hist, now, sys) {
		if i > 0 && l.size == Wide {
			c.Fill(draw.Rect{X: l.x0, Y: y, W: l.tw, H: 1}, m.th.Glyph.LaneRule, m.st(m.th.Faint))
			y++
		}
		for j, g := range ln.gutter {
			if j < ln.rows {
				m.line(c, 1, y+j, l.gut, g...)
			}
		}
		ln.draw(draw.Rect{X: l.x0, Y: y, W: l.tw, H: ln.rows})
		y += ln.rows
	}
	y = m.drawEvents(c, l, y, now)
	y++ // breathing room above the table
	m.drawTable(c, l, y, m.h-1)
	m.drawFooter(c, l)
}

func (m *Model) drawHeader(c *draw.Canvas, l layout, s engine.SystemSample) {
	th := m.th
	left := []seg{{"procstream", m.bold(th.Accent)}, {"  " + currentUser() + "@" + m.static.Hostname, m.st(th.Muted)}}
	x := m.line(c, 1, 0, m.w-2, left...)

	var right []seg
	if l.size == Wide {
		if up, ok := s.Uptime.Get(); ok {
			right = append(right, seg{"up " + draw.Uptime(time.Duration(up)*time.Second), m.st(th.Muted)}, m.sep())
		}
	}
	if s.Load[0].OK() {
		right = append(right, seg{fmt.Sprintf("%.2f %.2f %.2f", s.Load[0].Or(0), s.Load[1].Or(0), s.Load[2].Or(0)), m.st(th.Sub)}, m.sep())
	}
	clock := time.Now().Format("15:04")
	if l.size == Wide {
		clock = time.Now().Format("15:04:05")
	}
	right = append(right, seg{clock, m.st(th.Sub)})
	rw := width(right...)
	m.line(c, m.w-1-rw, 0, rw, right...)

	if l.size != Wide {
		return
	}
	// Inline meters stay live, even in rewind, so "now" is never lost.
	x += 4
	meter := func(label string, v metric.Value, col color.Color, mw int) {
		if x+len(label)+mw+6 > m.w-1-rw-2 {
			return
		}
		x = m.line(c, x, 0, len(label)+1, seg{label + " ", m.st(th.Muted)})
		f, ok := v.Get()
		if !ok {
			f = math.NaN()
		}
		draw.Meter(c, x, 0, mw, f, th, col)
		x += mw + 1
		x = m.line(c, x, 0, 5, seg{or(v, draw.Percent), m.st(th.FG)}) + 3
	}
	meter("cpu", s.CPU, th.CPU(s.CPU.Or(0)), 10)
	meter("mem", share(s.MemUsed, s.MemTotal), th.Mem, 10)
	if t, ok := s.SwapTotal.Get(); ok && t > 0 { // no swap configured: no meter, rather than a fake 0%
		meter("swap", share(s.SwapUsed, s.SwapTotal), th.Mem, 6) // amber is reserved for rewind and root
	}
}

var userName = func() string {
	u, err := user.Current()
	if err != nil {
		return "?"
	}
	n := u.Username
	if i := strings.LastIndexByte(n, '\\'); i >= 0 { // Windows: DOMAIN\user
		n = n[i+1:]
	}
	return n
}()

func currentUser() string { return userName }

func (m *Model) drawModeRule(c *draw.Canvas, y int) {
	g := m.th.Glyph
	x := m.line(c, 1, y, m.w-2, seg{g.Live, m.st(m.th.OK)}, seg{" live ", m.st(m.th.Sub)})
	c.Fill(draw.Rect{X: x, Y: y, W: m.w - 1 - x, H: 1}, g.Rule, m.st(m.th.Faint))
}

func (m *Model) lanes(l layout, hist []engine.SystemSample, now time.Time, s engine.SystemSample) []lane {
	th, g := m.th, m.th.Glyph
	tw := l.tw
	wide := l.size == Wide

	cpu := series(hist, tw, now, func(s engine.SystemSample) metric.Value { return s.CPU })
	cpuRows := 4
	if wide {
		cpuRows = 6
	}
	cpuGut := [][]seg{{{"cpu", m.st(th.Muted)}}, {{or(s.CPU, draw.Percent), m.bold(th.CPU(s.CPU.Or(0)))}}}
	if f, ok := s.Freq.Get(); ok {
		cpuGut = append(cpuGut, []seg{{fmt.Sprintf("%.1f GHz", f/1000), m.st(th.Muted)}})
	}
	lanes := []lane{{rows: cpuRows, gutter: cpuGut, draw: func(r draw.Rect) {
		draw.Area(m.canvas, r, cpu, g, func(row, rows int) color.Color {
			return th.CPU(1 - float64(row)/float64(max(rows-1, 1)))
		})
	}}}

	if wide && len(s.Cores) > 0 {
		cores, label := m.coreSeries(hist, tw, now, len(s.Cores))
		lanes = append(lanes, lane{rows: (len(cores) + 1) / 2,
			gutter: [][]seg{{{"cores", m.st(th.Muted)}}, {{label, m.st(th.Faint)}}},
			draw:   func(r draw.Rect) { draw.Heat(m.canvas, r, cores, th) }})
	}

	used := series(hist, tw, now, func(s engine.SystemSample) metric.Value { return share(s.MemUsed, s.MemTotal) })
	withCache := series(hist, tw, now, func(s engine.SystemSample) metric.Value {
		u, ok1 := s.MemUsed.Get()
		ca, ok2 := s.MemCached.Get()
		t, ok3 := s.MemTotal.Get()
		if !ok1 || !ok2 || !ok3 || t <= 0 {
			return metric.Unavailable("no cache")
		}
		return metric.Of(math.Min(1, (u+ca)/t))
	})
	memGut := [][]seg{{{"mem", m.st(th.Muted)}}, {{draw.Size(s.MemUsed), m.bold(th.Mem)}}}
	if wide {
		memGut = append(memGut, []seg{{"of " + draw.Size(s.MemTotal), m.st(th.Muted)}})
	}
	memRows := 2
	if wide {
		memRows = 3
	}
	lanes = append(lanes, lane{rows: memRows, gutter: memGut, draw: func(r draw.Rect) {
		draw.Stacked(m.canvas, r, used, withCache, g, th.Mem, th.MemCache)
	}})

	lanes = append(lanes, m.ioLane(l, hist, now, "net", g.Started, s.NetRx, s.NetTx,
		func(s engine.SystemSample) metric.Value { return s.NetRx },
		func(s engine.SystemSample) metric.Value { return s.NetTx }, 100<<10))
	if wide {
		lanes = append(lanes, m.ioLane(l, hist, now, "disk", "r", s.DiskRead, s.DiskWrite,
			func(s engine.SystemSample) metric.Value { return s.DiskRead },
			func(s engine.SystemSample) metric.Value { return s.DiskWrite }, 1<<20))
	}
	return lanes
}

// ioLane draws in (download, read) rising above a midline and out (upload, write)
// hanging below it, on one shared scale so the two compare honestly.
func (m *Model) ioLane(l layout, hist []engine.SystemSample, now time.Time, name, _ string, in, out metric.Value,
	fin, fout func(engine.SystemSample) metric.Value, floor float64) lane {
	th, g := m.th, m.th.Glyph
	up := series(hist, l.tw, now, fin)
	down := series(hist, l.tw, now, fout)
	top := math.Max(floor, peak(up, down)) // a floor keeps idle noise from filling the lane
	half := 1
	if l.size == Wide && name == "net" {
		half = 2
	}
	inG, outG := "↓", "↑"
	if name == "disk" {
		inG, outG = "r", "w"
	}
	if !g.Unicode {
		inG, outG = "v", "^"
		if name == "disk" {
			inG, outG = "r", "w"
		}
	}
	rate := func(v metric.Value) string { return or(v, draw.Size) }
	var gut [][]seg
	switch {
	case l.size != Wide:
		gut = [][]seg{{{inG, m.st(th.Rx)}, {rate(in), m.st(th.Sub)}}, {{outG, m.st(th.Tx)}, {rate(out), m.st(th.Sub)}}}
	case name == "net":
		gut = [][]seg{{{"net", m.st(th.Muted)}}, {{inG + " " + rate(in), m.bold(th.Rx)}}, {{outG + " " + rate(out), m.bold(th.Tx)}},
			{{"scale " + draw.Bytes(top), m.st(th.Faint)}}}
	default:
		gut = [][]seg{{{"disk ", m.st(th.Muted)}, {inG + " " + rate(in), m.st(th.Rx)}}, {{"     " + outG + " " + rate(out), m.st(th.Tx)}}}
	}
	return lane{rows: half * 2, gutter: gut, draw: func(r draw.Rect) {
		draw.Area(m.canvas, draw.Rect{X: r.X, Y: r.Y, W: r.W, H: half}, scale(up, top), g, func(int, int) color.Color { return th.Rx })
		draw.Down(m.canvas, draw.Rect{X: r.X, Y: r.Y + half, W: r.W, H: half}, scale(down, top), g, th.Tx)
	}}
}

// coreSeries returns per-core series, averaged into at most 8 bands so the strip stays 4 rows.
func (m *Model) coreSeries(hist []engine.SystemSample, tw int, now time.Time, n int) ([][]float64, string) {
	bands := min(n, 8)
	per := (n + bands - 1) / bands
	out := make([][]float64, bands)
	for b := range out {
		lo, hi := b*per, min(n, (b+1)*per)
		out[b] = series(hist, tw, now, func(s engine.SystemSample) metric.Value {
			sum, cnt := 0.0, 0
			for i := lo; i < hi && i < len(s.Cores); i++ {
				if v, ok := s.Cores[i].Get(); ok {
					sum += v
					cnt++
				}
			}
			if cnt == 0 {
				return metric.Unavailable("no core data")
			}
			return metric.Of(sum / float64(cnt))
		})
	}
	label := fmt.Sprintf("0-%d", n-1)
	if m.th.Glyph.Unicode {
		label = fmt.Sprintf("0–%d", n-1)
	}
	if per > 1 {
		label += fmt.Sprintf(" ÷%d", per)
	}
	return out, label
}

// evMark is one notable event on the time axis.
type evMark struct {
	col   int
	start bool
	name  string
	at    time.Time
}

func (m *Model) notable(now time.Time, tw int) []evMark {
	from := now.Add(-time.Duration(tw) * step)
	var out []evMark
	for _, e := range m.eng.Events(from, now) {
		cpu, rss, ok := m.eng.Peak(e.Key)
		if !ok || (cpu < notableCPU && rss < notableRSS) {
			continue
		}
		col := tw - 1 - int(math.Round(float64(now.Sub(e.At))/float64(step)))
		out = append(out, evMark{col: col, start: e.Kind == engine.Started, name: e.Name, at: e.At})
	}
	return out
}

func (m *Model) drawEvents(c *draw.Canvas, l layout, y int, now time.Time) int {
	th, g := m.th, m.th.Glyph
	m.line(c, 1, y, l.gut, seg{"events", m.st(th.Muted)})
	c.Fill(draw.Rect{X: l.x0, Y: y, W: l.tw, H: 1}, g.Dot, m.st(th.Faint))
	marks := m.notable(now, l.tw)
	for _, e := range marks {
		if e.col < 0 || e.col >= l.tw {
			continue
		}
		if e.start {
			c.Set(l.x0+e.col, y, g.Started, m.st(th.OK))
		} else if c.At(l.x0+e.col, y).Ch != g.Started { // a start wins a shared column
			c.Set(l.x0+e.col, y, g.Exited, m.st(th.Sub))
		}
	}
	y++
	m.drawAxis(c, l, y)
	y++
	if l.size == Wide {
		m.drawEventLabels(c, l, y, marks)
		y++
	}
	return y
}

// drawAxis puts relative-time ticks under the chart, spaced so labels never collide.
func (m *Model) drawAxis(c *draw.Canvas, l layout, y int) {
	span := time.Duration(l.tw) * step
	every := time.Minute
	for _, d := range []time.Duration{15 * time.Second, 30 * time.Second, time.Minute, 2 * time.Minute, 5 * time.Minute, 10 * time.Minute} {
		if int(d/step) >= 12 && span/d <= 8 {
			every = d
			break
		}
	}
	nowX := l.x0 + l.tw - 3
	c.Text(nowX, y, 3, "now", m.st(m.th.Muted), "")
	for d := every; d < span; d += every {
		x := l.x0 + l.tw - 1 - int(d/step)
		label := "-" + shortDur(d)
		if m.th.Glyph.Unicode {
			label = "−" + shortDur(d)
		}
		if x < l.x0 || x+len(label) >= nowX-1 {
			continue
		}
		c.Text(x, y, len(label)+1, label, m.st(m.th.Muted), "")
	}
}

// shortDur labels a tick exactly: "30s", "1m", "1m30s".
func shortDur(d time.Duration) string {
	m, sec := int(d.Minutes()), int(d.Seconds())%60
	switch {
	case m == 0:
		return fmt.Sprintf("%ds", sec)
	case sec == 0:
		return fmt.Sprintf("%dm", m)
	}
	return fmt.Sprintf("%dm%02ds", m, sec)
}

// drawEventLabels names the newest notable events, merging repeats: "▲ chrome ×4".
func (m *Model) drawEventLabels(c *draw.Canvas, l layout, y int, marks []evMark) {
	type key struct {
		start bool
		name  string
	}
	count := map[key]int{}
	var order []key
	sort.Slice(marks, func(i, j int) bool { return marks[i].at.After(marks[j].at) })
	for _, e := range marks {
		k := key{e.start, e.name}
		if count[k] == 0 {
			order = append(order, k)
		}
		count[k]++
	}
	x := l.x0
	for _, k := range order {
		glyph, col, verb := m.th.Glyph.Started, m.th.OK, " started"
		if !k.start {
			glyph, col, verb = m.th.Glyph.Exited, m.th.Sub, " exited"
		}
		label := k.name + verb
		if n := count[k]; n > 1 {
			label = fmt.Sprintf("%s ×%d%s", k.name, n, verb)
		}
		segs := []seg{{glyph + " ", m.st(col)}, {label, m.st(m.th.Sub)}}
		if x+width(segs...) > l.x0+l.tw {
			break
		}
		x = m.line(c, x, y, l.tw, segs...) + 5
	}
}

func (m *Model) drawFooter(c *draw.Canvas, l layout) {
	y := m.h - 1
	var keys []seg
	pairs := [][2]string{{"/", "filter"}, {"x", "kill"}, {"[", "rewind"}, {":", "cmds"}, {"?", "help"}}
	if l.size == Wide {
		group := "group"
		if m.tbl.v.group && !m.tbl.v.tree {
			group = "ungroup"
		}
		pairs = [][2]string{{"/", "filter"}, {"s", "sort"}, {"a", group}, {"enter", "details"}, {"x", "kill"}, {"[", "rewind"}, {":", "commands"}, {"?", "help"}}
	}
	for i, p := range pairs {
		if i > 0 {
			keys = append(keys, m.sep())
		}
		keys = append(keys, m.key(p[0], p[1])...)
	}
	var right []seg
	if u := m.eng.Self(); l.size == Wide && u.RSS.OK() { // nothing until the first scan finds us
		right = []seg{{"procstream " + or(u.CPU, draw.CorePercent) + " " + m.th.Glyph.Dot + " " + or(u.RSS, draw.Size), m.st(m.th.Muted)}}
	}
	rw := width(right...)
	m.line(c, 1, y, m.w-2-rw-2, keys...)
	if rw > 0 {
		m.line(c, m.w-1-rw, y, rw, right...)
	}
}
