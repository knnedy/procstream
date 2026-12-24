package tui

import (
	"fmt"
	"image/color"
	"math"
	"os/user"
	"strings"
	"time"

	"github.com/knnedy/procstream/internal/engine"
	"github.com/knnedy/procstream/internal/metric"
	"github.com/knnedy/procstream/internal/theme"
	"github.com/knnedy/procstream/internal/tui/draw"
)

// step is the time one chart column covers: one system sample.
func (m *Model) step() time.Duration { sys, _ := m.eng.Intervals(); return sys }

// m.historySpan() is how far back the history bar reaches: everything the engine keeps.
func (m *Model) historySpan() time.Duration { return m.eng.HistorySpan() }

// Notable events: a process that reached this much CPU or memory while we watched it.
const (
	notableCPU = 10.0
	notableRSS = 256 << 20
)

// Charts the big chart can show, switched with 1-4.
const (
	chartCPU = iota
	chartMem
	chartNet
	chartDisk
)

var chartNames = [4]string{"CPU", "MEMORY", "NETWORK", "DISK"}

// layout is the size class one frame is drawn for.
type layout struct{ size Size }

func newLayout(w, h int) layout { return layout{size: classify(w, h)} }

// Rows of the fixed parts of the screen.
const (
	tilesWide, tilesCompact = 8, 4
	heroMax, heroMin        = 11, 7
)

// heroHeight gives the big chart what is left after the tiles, keeping 14 rows of processes.
func heroHeight(h int) int { return min(heroMax, max(heroMin, h-2-tilesWide-2-14)) }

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

// dsegs converts segments for draw.Panel titles.
func dsegs(segs ...seg) []draw.Seg {
	out := make([]draw.Seg, len(segs))
	for i, s := range segs {
		out[i] = draw.Seg{Text: s.text, Style: s.st}
	}
	return out
}

func warming(v metric.Value) bool { return !v.OK() && v.Reason() == "warming up" }
func or(v metric.Value, f func(metric.Value) string) string {
	if warming(v) {
		return "…"
	}
	return f(v)
}

// series maps samples to cols columns covering span back from now. Several samples in
// one column keep the highest (a spike never hides); a column with none is NaN (a gap).
func series(hist []engine.SystemSample, cols int, span time.Duration, now time.Time, f func(engine.SystemSample) metric.Value) []float64 {
	out := make([]float64, cols)
	for i := range out {
		out[i] = math.NaN()
	}
	per := float64(span) / float64(cols)
	for _, s := range hist {
		col := cols - 1 - int(math.Floor(float64(now.Sub(s.At))/per+0.5))
		if col < 0 || col >= cols {
			continue
		}
		if v, ok := f(s).Get(); ok && (math.IsNaN(out[col]) || v > out[col]) {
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

// busiest is the load of the busiest core, or unavailable without per-core data.
func busiest(cores []metric.Value) metric.Value {
	best, ok := 0.0, false
	for _, c := range cores {
		if v, got := c.Get(); got {
			best, ok = math.Max(best, v), true
		}
	}
	if !ok {
		if len(cores) > 0 && warming(cores[0]) {
			return cores[0] // still warming up, which is not the same as unavailable
		}
		return metric.Unavailable("no per-core data")
	}
	return metric.Of(best)
}

func memCacheShare(s engine.SystemSample) metric.Value {
	u, ok1 := s.MemUsed.Get()
	ca, ok2 := s.MemCached.Get()
	t, ok3 := s.MemTotal.Get()
	if !ok1 || !ok2 || !ok3 || t <= 0 {
		return metric.Unavailable("no cache")
	}
	return metric.Of(math.Min(1, (u+ca)/t))
}

// Floors keep idle noise from filling network and disk charts.
const (
	netFloor  = 100 << 10
	diskFloor = 1 << 20
)

func (m *Model) drawDeck(c *draw.Canvas) {
	l := newLayout(m.w, m.h)
	m.mo = m.momentNow() // every panel reads this one instant: live, or the rewind cursor
	m.strips = m.strips[:0]
	sys, now, hist := m.mo.sys, m.mo.at, m.mo.all

	m.drawHeader(c, l, sys)
	m.refreshRows(m.mo.procs.Procs, time.Now()) // the diagnosis reads leak watch from the rows' view
	m.drawDiagnosis(c, 1, sys, hist)
	y := 2
	if l.size == Wide {
		m.drawTiles(c, y, tilesWide, sys, hist, now)
		y += tilesWide
		hero := heroHeight(m.h)
		m.drawHero(c, draw.Rect{X: 0, Y: y, W: m.w, H: hero}, sys, hist, now)
		y += hero
	} else {
		m.drawCompactTiles(c, y, sys, hist, now)
		y += tilesCompact
	}
	body := draw.Rect{X: 0, Y: y, W: m.w, H: m.h - 2 - y}
	if l.size == Wide {
		dw := detailsWidth(m.w)
		body.W -= dw
		m.drawDetails(c, draw.Rect{X: body.W, Y: y, W: dw, H: body.H})
	}
	m.drawTable(c, body, l)
	m.drawHistoryBar(c, m.h-2, hist, m.mo.live)
	m.drawKeys(c, l)
	// a motion frame may redraw just the eased parts when nothing covers or dims them
	m.redraw.ok = m.help == nil && m.palette == nil && m.kill == nil && m.action == nil && m.copy == nil &&
		m.insp == nil && m.slow == nil && !m.comparing && !(m.detailsOpen && l.size != Wide) && !m.mo.rewind
	m.redraw.wide = l.size == Wide
	if m.help != nil {
		m.drawHelp(c)
	} else if m.palette != nil {
		m.drawPalette(c)
	} else if m.kill != nil {
		m.drawKill(c)
	} else if m.action != nil {
		m.drawAction(c)
	} else if m.copy != nil {
		m.drawCopy(c)
	} else if m.insp != nil {
		m.drawInspect(c)
	} else if m.slow != nil {
		m.drawSlowdowns(c)
	} else if m.comparing {
		m.drawCompare(c)
	} else if m.detailsOpen && l.size != Wide { // compact: details over the dimmed screen; keys stay lit
		draw.Dim(c, draw.Rect{X: 0, Y: 0, W: m.w, H: m.h - 1}, m.th)
		r := draw.Rect{X: 4, Y: 2, W: m.w - 8, H: m.h - 4}
		c.Clear(r)
		m.drawDetails(c, r)
	}
}

func (m *Model) drawHeader(c *draw.Canvas, l layout, s engine.SystemSample) {
	th, g := m.th, m.th.Glyph
	left := []seg{{g.Cursor + " ", m.bold(th.Accent)}, {"procstream", m.bold(th.FG)}}
	if m.opts.Demo != nil { // made-up data must never pass for this machine
		left = append(left, seg{"  ", draw.Style{}}, seg{" DEMO ", draw.Style{FG: th.Accent, Attr: draw.Bold | draw.Reverse}})
	}
	left = append(left, seg{"   " + currentUser() + "@" + m.static.Hostname, m.st(th.Sub)})
	if l.size == Wide {
		if m.static.Platform != "" {
			left = append(left, m.sep(), seg{m.static.Platform, m.st(th.Muted)})
		}
		if m.static.Cores > 0 {
			left = append(left, m.sep(), seg{fmt.Sprintf("%d cores", m.static.Cores), m.st(th.Muted)})
		}
		if up, ok := s.Uptime.Get(); ok {
			left = append(left, m.sep(), seg{"up " + draw.Uptime(time.Duration(up)*time.Second), m.st(th.Muted)})
		}
	}
	at := s.At.Local() // the sample's moment, so a replay or rewind shows its own time
	if s.At.IsZero() {
		at = time.Now()
	}
	clock := at.Format("15:04")
	if l.size == Wide {
		clock = at.Format("15:04:05")
	}
	right := []seg{{g.Live + " ", m.st(th.OK)}, {"LIVE", m.bold(th.OK)}, {"   " + clock, m.st(th.Sub)}}
	if bat := m.batterySegs(s.Battery, l.size == Wide); len(bat) > 0 && m.w-width(right...)-width(bat...)-3 >= width(left...)+2 {
		right = append(append(bat, seg{"   ", draw.Style{}}), right...)
	}
	if m.mo.rewind { // the amber badge says which moment, and esc is the way back
		ago := draw.Ago(m.mo.live.Sub(m.mo.at))
		if m.mo.live.Sub(m.mo.at) < time.Second {
			ago = "frozen"
		}
		right = []seg{{" " + m.rewindGlyph() + " " + at.Format("15:04:05") + " " + g.Dot + " " + ago + " ", draw.Style{FG: th.Time, Attr: draw.Bold | draw.Reverse}}}
		kw := draw.KeycapWidth("esc", "live")
		rw := width(right...)
		draw.Keycap(c, m.w-1-kw, 0, m.w-1, "esc", "live", th)
		m.line(c, m.w-1-kw-2-rw, 0, rw, right...)
		m.line(c, 1, 0, m.w-kw-rw-6, left...)
		return
	}
	rw := width(right...)
	m.line(c, 1, 0, m.w-rw-4, left...)
	m.line(c, m.w-1-rw, 0, rw, right...)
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

// metricColor is the hue a chart owns.
func (m *Model) metricColor(i int) color.Color {
	switch i {
	case chartMem:
		return m.th.Mem
	case chartNet:
		return m.th.Net
	case chartDisk:
		return m.th.Disk
	}
	return m.th.Accent
}

func (m *Model) rewindGlyph() string {
	if m.th.Glyph.Unicode {
		return "◀"
	}
	return "<"
}

// tileTime is a tile's border note: the cursor's time while rewinding, nothing live.
func (m *Model) tileTime() []seg {
	if !m.mo.rewind || m.size() != Wide { // compact tiles have no room; the header says when
		return nil
	}
	return []seg{{clock(m.mo.at), m.st(m.th.Time)}}
}

// tileRects splits the width into four tiles, the remainder going to the last.
func (m *Model) tileRects(y, h int) [4]draw.Rect {
	var out [4]draw.Rect
	w := m.w / 4
	for i := range out {
		out[i] = draw.Rect{X: i * w, Y: y, W: w, H: h}
	}
	out[3].W = m.w - 3*w
	return out
}

func (m *Model) tilePanel(i int, r draw.Rect, focused bool, right []seg) draw.Panel {
	th := m.th
	title := []seg{{fmt.Sprint(i + 1), m.st(th.Muted)}, {" " + chartNames[i], m.bold(th.Sub)}}
	p := draw.Panel{Border: th.Border, Fill: th.Panel}
	if focused {
		title[1].st = m.bold(m.metricColor(i))
		p.Border, p.Fill = m.metricColor(i), th.Raised
	}
	if r.W < 24 { // compact: just the name
		title = title[1:]
		title[0].text = strings.TrimSpace(title[0].text)
	}
	p.Title, p.Right = dsegs(title...), dsegs(right...)
	return p
}

// tileValue is the big number of a tile split into digits and unit, or a short text
// when there is no number to show (warming up, unavailable).
type tileValue struct {
	num, unit, label, text string
}

func sizeValue(v metric.Value, suffix string) tileValue {
	if warming(v) {
		return tileValue{text: "…"}
	}
	if !v.OK() {
		return tileValue{text: "n/a"}
	}
	s := draw.Size(v)
	num, unit, _ := strings.Cut(s, " ")
	return tileValue{num: num, unit: unit + suffix}
}

func (m *Model) drawTiles(c *draw.Canvas, y, h int, s engine.SystemSample, hist []engine.SystemSample, now time.Time) {
	th, g := m.th, m.th.Glyph
	rects := m.tileRects(y, h)
	m.tileY0, m.tileY1 = y, y+h
	span := m.heroSpan(m.w)
	in, out := m.ioGlyphs()

	for i, r := range rects {
		m.tilePanel(i, r, m.chart == i, m.tileTime()).Draw(c, r, g)
		ir := r.Inner()
		x, sw := ir.X+2, ir.W-4
		var val tileValue
		var facts [3][]seg
		var caption []seg
		switch i {
		case chartCPU:
			if v, ok := s.CPU.Get(); ok {
				val = tileValue{num: fmt.Sprintf("%.0f", m.ease("cpu", v*100, 10)), unit: "%"}
			} else {
				val = tileValue{text: or(s.CPU, draw.Percent)}
			}
			if b, ok := busiest(s.Cores).Get(); ok {
				facts[0] = []seg{{"top core ", m.st(th.Muted)}, {fmt.Sprintf("%3.0f%%", b*100), m.bold(th.CPU(b))}}
			}
			fact := []seg{{fmt.Sprintf("%d cores", m.static.Cores), m.st(th.Muted)}}
			if f, ok := s.Freq.Get(); ok {
				fact = append(fact, seg{fmt.Sprintf("  %.1f GHz", f/1000), m.st(th.Sub)})
			}
			facts[1] = fact
			if t, ok := s.Temp.Get(); ok {
				facts[2] = []seg{{"temp ", m.st(th.Muted)}, {m.degrees(t), m.bold(m.tempColor(t))}}
			}
			if s.Load[0].OK() {
				caption = []seg{{fmt.Sprintf("load %.2f %.2f %.2f", s.Load[0].Or(0), s.Load[1].Or(0), s.Load[2].Or(0)), m.st(th.Muted)}}
			}
			draw.Spark(c, x, ir.Y+4, sw, series(hist, sw, span, now, func(h engine.SystemSample) metric.Value { return h.CPU }), g, th.CPU)
		case chartMem:
			val = sizeValue(m.easeValue("mem", s.MemUsed, s.MemTotal.Or(0)/200), "")
			facts[0] = []seg{{"of ", m.st(th.Muted)}, {draw.Size(s.MemTotal), m.st(th.FG)}}
			if t, ok := s.SwapTotal.Get(); ok && t > 0 { // no swap configured: say so, not a fake 0%
				facts[1] = []seg{{"swap ", m.st(th.Muted)}, {draw.Percent(share(s.SwapUsed, s.SwapTotal)), m.st(th.Sub)}}
			} else if ok {
				facts[1] = []seg{{"no swap", m.st(th.Muted)}}
			}
			m.memMeter(c, x, ir.Y+4, sw, s)
			sq := "#"
			if g.Unicode {
				sq = "■"
			}
			cq := sq
			if m.cacheGlyph() != g.Eighths[7] {
				cq = m.cacheGlyph()
			}
			caption = []seg{{sq, m.st(th.Mem)}, {" used ", m.st(th.Muted)}, {cq, m.st(th.MemCache)}, {" cache ", m.st(th.Muted)}, {g.H, m.st(th.Faint)}, {" free", m.st(th.Muted)}}
		case chartNet, chartDisk:
			vIn, vOut, fin, fout, floor := s.NetRx, s.NetTx, rxOf, txOf, float64(netFloor)
			cIn, cOut, gIn, gOut, label := th.Net, th.NetOut, in, out, "down"
			if i == chartDisk {
				vIn, vOut, fin, fout, floor = s.DiskRead, s.DiskWrite, readOf, writeOf, diskFloor
				cIn, cOut, gIn, gOut, label = th.Disk, th.DiskOut, "r", "w", "read"
			}
			val = sizeValue(m.easeValue(label, vIn, math.Max(64<<10, 0.5*vIn.Or(0))), "/s") // a download starting, not jitter
			up := series(hist, sw, span, now, fin)
			top := math.Max(floor, peak(up, series(hist, sw, span, now, fout)))
			facts[0] = []seg{{gIn + " ", m.bold(cIn)}, {label, m.st(th.Muted)}}
			facts[1] = []seg{{gOut + " ", m.bold(cOut)}, {or(vOut, draw.Rate), m.st(th.Sub)}}
			facts[2] = []seg{{"peak " + draw.Bytes(peak(up)) + "/s", m.st(th.Muted)}}
			if name := busiestIface(hist, now.Add(-span)); name != "" && i == chartNet {
				facts[2] = []seg{{name, m.st(th.Muted)}}
			}
			if d, ok := rootDisk(s, g.Dot); ok && i == chartDisk {
				facts[2] = []seg{{d, m.st(th.Muted)}}
			}
			caption = []seg{{"scale " + draw.Bytes(top) + "/s", m.st(th.Muted)}}
			draw.Spark(c, x, ir.Y+4, sw, scale(up, top), g, func(float64) color.Color { return cIn })
		}
		col := m.metricColor(i)
		if i == chartCPU {
			col = th.CPU(s.CPU.Or(0))
		}
		end := m.bigValue(c, x, ir.Y+1, val, col)
		m.facts(c, r, ir, end, facts)
		m.line(c, x, ir.Y+5, sw, caption...)
	}
}

// bigValue draws a tile's number three rows tall, its unit on the bottom row and its
// label on the top row; it returns the x after them.
func (m *Model) bigValue(c *draw.Canvas, x, y int, v tileValue, col color.Color) int {
	th := m.th
	if v.num == "" {
		return m.line(c, x, y+1, 10, seg{v.text, m.st(th.Muted)})
	}
	if !th.Glyph.Unicode { // the block font turns to unreadable #s in ASCII: plain bold text
		return m.line(c, x, y+1, 14, seg{v.num + " ", m.bold(col)}, seg{v.unit, m.bold(th.Sub)})
	}
	end := draw.Big(c, x, y, v.num, col, th.Glyph) + 1
	if v.label != "" {
		m.line(c, end, y, 12, seg{v.label, m.st(th.Muted)})
	}
	return m.line(c, end, y+2, 8, seg{v.unit, m.bold(th.Sub)})
}

// factsCol is where tile facts start, from the tile's left edge (as in the mockup).
const factsCol = 21

// facts draws up to three short lines in a column at the tile's right, moving left on
// narrow tiles and left out when they would touch the big number.
func (m *Model) facts(c *draw.Canvas, r, ir draw.Rect, after int, facts [3][]seg) {
	fw := max(width(facts[0]...), width(facts[1]...), width(facts[2]...))
	fx := min(r.X+factsCol, ir.X+ir.W-1-fw)
	if fw == 0 || fx < after+2 {
		return
	}
	for j, f := range facts {
		m.line(c, fx, ir.Y+1+j, fw, f...)
	}
}

// busiestIface names the interface that moved the most bytes since from, or the first
// one when nothing moved; empty when the OS lists none.
func busiestIface(hist []engine.SystemSample, from time.Time) string {
	total := map[string]float64{}
	first := ""
	for _, s := range hist {
		for _, f := range s.Ifaces {
			if first == "" {
				first = f.Name
			}
			if s.At.Before(from) {
				continue
			}
			total[f.Name] += f.Rx.Or(0) + f.Tx.Or(0)
		}
	}
	best, most := first, 0.0
	for name, v := range total {
		if v > most || (v == most && v > 0 && name < best) {
			best, most = name, v
		}
	}
	return best
}

// rootDisk names the disk holding / (or the first one) with how full it is: "nvme0n1 · 41%".
func rootDisk(s engine.SystemSample, dot string) (string, bool) {
	if len(s.Disks) == 0 {
		return "", false
	}
	d := s.Disks[0]
	for _, x := range s.Disks {
		if x.Mount == "/" || strings.EqualFold(x.Mount, `C:\`) {
			d = x
		}
	}
	name := d.Device[strings.LastIndexAny(d.Device, `/\`)+1:]
	if t := strings.TrimRight(name, "0123456789"); strings.HasPrefix(name, "nvme") && strings.HasSuffix(t, "p") {
		name = strings.TrimSuffix(t, "p") // nvme0n1p2 is a partition of nvme0n1
	} else if strings.HasPrefix(name, "sd") || strings.HasPrefix(name, "vd") {
		name = t
	}
	if d.Total == 0 {
		return name, name != ""
	}
	return fmt.Sprintf("%s %s %.0f%%", name, dot, float64(d.Used)/float64(d.Total)*100), true
}

// memMeter draws used, cache and free across w cells.
func (m *Model) memMeter(c *draw.Canvas, x, y, w int, s engine.SystemSample) {
	th, g := m.th, m.th.Glyph
	used := share(s.MemUsed, s.MemTotal).Or(math.NaN())
	withCache := memCacheShare(s).Or(used)
	if math.IsNaN(used) {
		return
	}
	used, withCache = m.ease("memUsed", used, 0.5/float64(w)), m.ease("memCache", withCache, 0.5/float64(w))
	for i := 0; i < w; i++ {
		t := (float64(i) + 0.5) / float64(w)
		switch {
		case t < used:
			c.Set(x+i, y, g.Eighths[7], m.st(th.Mem))
		case t < withCache:
			c.Set(x+i, y, m.cacheGlyph(), m.st(th.MemCache))
		default:
			c.Set(x+i, y, g.H, m.st(th.Faint))
		}
	}
}

// cacheGlyph tells cache from used without colour, where both would be the same block.
func (m *Model) cacheGlyph() string {
	if m.th.Depth == theme.NoColor {
		return "="
	}
	return m.th.Glyph.Eighths[7]
}

func rxOf(s engine.SystemSample) metric.Value    { return s.NetRx }
func txOf(s engine.SystemSample) metric.Value    { return s.NetTx }
func readOf(s engine.SystemSample) metric.Value  { return s.DiskRead }
func writeOf(s engine.SystemSample) metric.Value { return s.DiskWrite }

func (m *Model) ioGlyphs() (string, string) {
	if m.th.Glyph.Unicode {
		return "↓", "↑"
	}
	return "v", "^"
}

// drawCompactTiles is the 80x24 version: name, value line and a sparkline or meter.
func (m *Model) drawCompactTiles(c *draw.Canvas, y int, s engine.SystemSample, hist []engine.SystemSample, now time.Time) {
	th, g := m.th, m.th.Glyph
	rects := m.tileRects(y, tilesCompact)
	m.tileY0, m.tileY1 = y, y+tilesCompact
	in, out := m.ioGlyphs()
	for i, r := range rects {
		m.tilePanel(i, r, false, m.tileTime()).Draw(c, r, g)
		ir := r.Inner()
		x, sw := ir.X+1, ir.W-2
		span := time.Duration(sw*4) * m.step()
		var vals []seg
		switch i {
		case chartCPU:
			vals = []seg{{or(s.CPU, draw.Percent), m.bold(th.FG)}}
			if b, ok := busiest(s.Cores).Get(); ok {
				vals = append(vals, seg{fmt.Sprintf("  top %.0f%%", b*100), m.st(th.Muted)})
			}
			if t, ok := s.Temp.Get(); ok && width(vals...)+6 <= sw {
				vals = append(vals, seg{" " + m.degrees(t), m.bold(m.tempColor(t))})
			}
			draw.Spark(c, x, ir.Y+1, sw, series(hist, sw, span, now, func(h engine.SystemSample) metric.Value { return h.CPU }), g, th.CPU)
		case chartMem:
			vals = []seg{{draw.Size(s.MemUsed), m.bold(th.FG)}, {"  " + draw.Percent(share(s.MemUsed, s.MemTotal)), m.st(th.Muted)}}
			m.memMeter(c, x, ir.Y+1, sw, s)
		case chartNet, chartDisk:
			vIn, vOut, fin, floor, cIn, cOut, gIn, gOut := s.NetRx, s.NetTx, rxOf, float64(netFloor), th.Net, th.NetOut, in, out
			if i == chartDisk {
				vIn, vOut, fin, floor, cIn, cOut, gIn, gOut = s.DiskRead, s.DiskWrite, readOf, diskFloor, th.Disk, th.DiskOut, "r", "w"
			}
			vals = []seg{{gIn, m.bold(cIn)}, {or(vIn, draw.Size) + " ", m.st(th.FG)}, {gOut, m.bold(cOut)}, {or(vOut, draw.Size), m.st(th.FG)}}
			up := series(hist, sw, span, now, fin)
			draw.Spark(c, x, ir.Y+1, sw, scale(up, math.Max(floor, peak(up))), g, func(float64) color.Color { return cIn })
		}
		m.line(c, x, ir.Y, sw, vals...)
	}
}

// heroSpan is the time the big chart and the tile sparklines cover: one second per column.
func (m *Model) heroSpan(w int) time.Duration { return time.Duration(max(10, w-40)) * m.step() }

// windowLabel names a span the way people say it: "last 2½ min", "last 45 s".
func (m *Model) windowLabel(d time.Duration) string {
	if d < time.Minute {
		return fmt.Sprintf("last %d s", int(d.Seconds()))
	}
	halves := int(d / (30 * time.Second))
	s := fmt.Sprint(halves / 2)
	if halves%2 == 1 {
		half := "½"
		if !m.th.Glyph.Unicode {
			half = ".5"
		}
		s += half
	}
	return "last " + s + " min"
}

// drawHero is the big chart: the metric picked with 1-4 over the last minutes, with
// gridlines, a time axis and, for CPU, a bar per core.
func (m *Model) drawHero(c *draw.Canvas, r draw.Rect, s engine.SystemSample, hist []engine.SystemSample, now time.Time) {
	th, g := m.th, m.th.Glyph
	ir := r.Inner()
	chartH := ir.H - 1
	lx, cx := ir.X+1, ir.X+7

	bars := m.coreBars(s)
	gaugeW := 0
	if m.chart == chartCPU && len(bars) > 0 {
		gaugeW = len(bars)*barPitch(len(bars), len(s.Cores)) + 3
	}
	cw := max(10, ir.X+ir.W-1-gaugeW-cx)
	span := time.Duration(cw) * m.step()
	if m.mo.rewind { // the whole history, ending now, with the cursor somewhere in it
		span, now = m.historySpan(), m.mo.live
	}
	body := draw.Rect{X: cx, Y: ir.Y, W: cw, H: chartH}
	m.strips = append(m.strips, timeStrip{x: cx, w: cw, y0: ir.Y, y1: ir.Y + chartH + 1, span: span, end: now})

	col := m.metricColor(m.chart)
	title := []seg{{chartNames[m.chart], m.bold(col)}, m.sep(), {m.windowLabel(span), m.st(th.Muted)}}
	var right []seg
	if gaugeW > 0 {
		l, r := "▕ ", " ▏"
		if !g.Unicode {
			l, r = "| ", " |"
		}
		label := "per core"
		if len(s.Cores) > len(bars) {
			label = "busiest per range"
		}
		right = []seg{{l, m.st(th.Faint)}, {label, m.st(th.Muted)}, {r, m.st(th.Faint)}}
	}

	// Network and disk: in rises from the midline, out hangs below it, one shared scale.
	var up, down []float64
	var top float64
	fin, fout, floor, cIn, cOut := rxOf, txOf, float64(netFloor), th.Net, th.NetOut
	if m.chart == chartNet || m.chart == chartDisk {
		if m.chart == chartDisk {
			fin, fout, floor, cIn, cOut = readOf, writeOf, diskFloor, th.Disk, th.DiskOut
		}
		up, down = series(hist, cw, span, now, fin), series(hist, cw, span, now, fout)
		top = math.Max(floor, peak(up, down))
		title = append(title, m.sep(), seg{"scale " + draw.Bytes(top) + "/s", m.st(th.Muted)})
	}
	draw.Panel{Border: th.Border, Fill: th.Panel, Title: dsegs(title...), Right: dsegs(right...)}.Draw(c, r, g)

	switch m.chart {
	case chartCPU:
		m.gridlines(c, lx, body, [3]string{"100%", " 50%", "  0%"})
		cpu := series(hist, cw, span, now, func(h engine.SystemSample) metric.Value { return h.CPU })
		if g.HalfTop == "▀" && (th.Depth == theme.TrueColor || th.Depth == theme.ANSI256) {
			draw.AreaSmooth(c, body, cpu, g, th.CPUArea)
		} else { // 16 colours have no in-between shades: a colour per row
			draw.Area(c, body, cpu, g, func(row, rows int) color.Color {
				return th.CPU(0.35 + 0.65*(1-float64(row)/float64(max(rows-1, 1))))
			})
		}
	case chartMem:
		m.gridlines(c, lx, body, [3]string{"100%", " 50%", "  0%"})
		used := series(hist, cw, span, now, func(h engine.SystemSample) metric.Value { return share(h.MemUsed, h.MemTotal) })
		draw.Stacked(c, body, used, series(hist, cw, span, now, memCacheShare), g, th.Mem, th.MemCache)
	default:
		gIn, gOut := m.ioGlyphs()
		lIn, lOut := gIn+" in", gOut+" out"
		if m.chart == chartDisk {
			lIn, lOut = "read", "write"
		}
		half := chartH / 2
		for x := cx; x < cx+cw; x += 2 {
			c.Set(x, ir.Y+half-1, g.Dot, m.st(th.Faint))
		}
		draw.Area(c, draw.Rect{X: cx, Y: ir.Y, W: cw, H: half}, scale(up, top), g, func(int, int) color.Color { return cIn })
		draw.Down(c, draw.Rect{X: cx, Y: ir.Y + half, W: cw, H: chartH - half}, scale(down, top), g, cOut)
		m.line(c, lx, ir.Y, 6, seg{lIn, m.st(cIn)})
		m.line(c, lx, ir.Y+chartH-1, 6, seg{lOut, m.st(cOut)})
	}
	m.drawAxis(c, cx, cw, ir.Y+chartH, span)
	m.drawMarks(c, m.strips[len(m.strips)-1], r.Y)
	if m.mo.rewind {
		x := cx + cw - 1 - int(now.Sub(m.mo.at)*time.Duration(cw)/span)
		m.drawCursor(c, body, x, r.Y)
		label := clock(m.mo.at)
		lx := max(cx, min(cx+cw-len(label)-5, x-len(label)/2)) // never over "now"
		c.Text(lx-1, ir.Y+chartH, len(label)+2, " "+label+" ", m.bold(th.Time), "")
	}
	m.redraw.bars = draw.Rect{}
	if gaugeW > 0 {
		m.drawCoreBars(c, r, bars, ir.X+ir.W-gaugeW+1, ir.Y, chartH)
		x0 := ir.X + ir.W - gaugeW + 1
		m.redraw.bars, m.redraw.hero = draw.Rect{X: x0, Y: ir.Y, W: ir.X + ir.W - x0, H: chartH + 1}, r
	}
}

// gridlines draws dotted lines at 100%, 50% and 0% of body with labels left of it.
func (m *Model) gridlines(c *draw.Canvas, lx int, body draw.Rect, labels [3]string) {
	th := m.th
	for i, y := range []int{body.Y, body.Y + (body.H-1)/2, body.Y + body.H - 1} {
		m.line(c, lx, y, 5, seg{labels[i], m.st(th.Muted)})
		for x := body.X; x < body.X+body.W; x += 2 {
			c.Set(x, y, th.Glyph.Dot, m.st(th.Faint))
		}
	}
}

// coreBar is one bar of the core gauges: a core, or a range showing its busiest.
type coreBar struct {
	label string
	v     float64
	warm  bool // no value yet because the first sample has nothing to compare with
}

// maxCoreBars keeps the gauges narrow; more cores share a bar.
const maxCoreBars = 8

func (m *Model) coreBars(s engine.SystemSample) []coreBar {
	n := len(s.Cores)
	if n == 0 {
		return nil
	}
	nbars := min(n, maxCoreBars)
	per := (n + nbars - 1) / nbars
	var out []coreBar
	for lo := 0; lo < n; lo += per {
		hi := min(n, lo+per)
		bv := busiest(s.Cores[lo:hi])
		b := bv.Or(math.NaN())
		label := fmt.Sprintf("c%d", lo)
		if hi-lo > 1 {
			label = fmt.Sprintf("%d-%d", lo, hi-1)
		}
		out = append(out, coreBar{label, b, warming(bv)})
	}
	return out
}

// barPitch is the cells per bar: wider when ranges need longer labels.
func barPitch(bars, cores int) int {
	if cores > bars {
		return 6
	}
	if bars > 4 {
		return 5
	}
	return 6
}

func (m *Model) drawCoreBars(c *draw.Canvas, r draw.Rect, bars []coreBar, x0, y0, h int) {
	th, g := m.th, m.th.Glyph
	for y := y0; y <= y0+h; y++ {
		c.Set(x0-2, y, g.V, m.st(th.Faint))
	}
	pitch := barPitch(len(bars), len(m.eng.LatestSystem().Cores))
	for i, b := range bars {
		bx := x0 + i*pitch
		col := th.CPU(b.v)
		draw.VBar(c, draw.Rect{X: bx, Y: y0, W: 3, H: h}, b.v, g, col, th.Faint)
		val := "n/a"
		if b.warm {
			val = "  …"
		}
		if !math.IsNaN(b.v) {
			val = fmt.Sprintf("%3.0f", b.v*100)
		}
		m.line(c, bx, y0+h, 4, seg{val, m.bold(col)})
		m.line(c, bx, r.Y+r.H-1, pitch-1, seg{" " + b.label, m.st(th.Muted)})
	}
}

// drawAxis puts relative-time ticks under a chart, spaced so labels never collide.
func (m *Model) drawAxis(c *draw.Canvas, x0, tw, y int, span time.Duration) {
	per := span / time.Duration(max(1, tw)) // time one column covers
	every := 10 * time.Minute
	for _, d := range []time.Duration{15 * time.Second, 30 * time.Second, time.Minute, 2 * time.Minute, 5 * time.Minute, 10 * time.Minute} {
		if int(d/per) >= 12 && span/d <= 5 {
			every = d
			break
		}
	}
	nowX := x0 + tw - 3
	c.Text(nowX, y, 3, "now", m.st(m.th.Muted), "")
	for d := every; d <= span; d += every {
		x := max(x0+len(shortDur(d))/2+1, x0+tw-1-int(d/per)) // the oldest label sits at the left edge
		label := "-" + shortDur(d)
		if m.th.Glyph.Unicode {
			label = "−" + shortDur(d)
		}
		x -= len([]rune(label)) / 2
		if x < x0 || x+len(label) >= nowX-1 {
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

// drawHistoryBar is the whole history as one row of CPU, ending in the mode. Faint dots
// mark the time before ProcStream started, so an empty stretch never reads as idle.
func (m *Model) drawHistoryBar(c *draw.Canvas, y int, hist []engine.SystemSample, now time.Time) {
	th, g := m.th, m.th.Glyph
	label := seg{" HISTORY ", draw.Style{FG: th.Muted, BG: th.Track, Attr: draw.Bold}}
	mode := []seg{{g.Live + " ", m.st(th.OK)}, {"LIVE", m.bold(th.OK)}}
	if m.mo.rewind {
		label = seg{" " + m.rewindGlyph() + " REWIND ", draw.Style{FG: th.Time, Attr: draw.Bold | draw.Reverse}}
		mode = []seg{{strings.TrimSuffix(draw.Ago(now.Sub(m.mo.at)), " ago") + " ago", m.bold(th.Time)}}
		if now.Sub(m.mo.at) < time.Second {
			mode[0].text = "frozen"
		}
	}
	x := m.line(c, 1, y, 10, label) + 1
	l, r := "▕", "▏"
	if !g.Unicode {
		l, r = "|", "|"
	}
	sw := m.w - x - 2 - max(width(mode...), 7) - 3
	if sw < 10 {
		return
	}
	c.Set(x, y, l, m.st(th.Faint))
	vals := series(hist, sw, m.historySpan(), now, func(h engine.SystemSample) metric.Value { return h.CPU })
	for i, v := range vals {
		if math.IsNaN(v) {
			c.Set(x+1+i, y, g.Dot, m.st(th.Faint))
		} else {
			vals[i] = math.Max(v, 0.13) // sampled but idle still shows
		}
	}
	draw.Spark(c, x+1, y, sw, vals, g, th.CPU)
	m.strips = append(m.strips, timeStrip{x: x + 1, w: sw, y0: y, y1: y + 1, span: m.historySpan(), end: now})
	m.drawMarks(c, m.strips[len(m.strips)-1], y)
	if m.mo.rewind {
		cx := x + sw - int(now.Sub(m.mo.at)*time.Duration(sw)/m.historySpan())
		if cx+1 < x+1+sw {
			draw.Dim(c, draw.Rect{X: cx + 1, Y: y, W: x + sw - cx, H: 1}, th)
		}
		c.Set(cx, y, g.Eighths[7], m.st(th.Time))
	}
	c.Set(x+1+sw, y, r, m.st(th.Faint))
	m.line(c, x+sw+3, y, width(mode...), mode...)
}

// drawKeys is the bottom row: keycaps for the main actions, and ProcStream's own usage.
func (m *Model) drawKeys(c *draw.Canvas, l layout) {
	th := m.th
	y := m.h - 1
	enter := "enter"
	if th.Glyph.Unicode {
		enter = "⏎"
	}
	// Only keys the screen does not show elsewhere; the last ones fall off when it is narrow.
	pairs := [][2]string{{enter, "details"}, {"x", "kill"}, {"[", "rewind"}, {"i", "slowdowns"}, {":", "all commands"}}
	if m.detailsOpen && l.size != Wide {
		pairs = [][2]string{{"esc", "close"}, {"j", "next"}, {"k", "previous"}}
	}
	var right []seg
	if l.size == Wide {
		pairs = [][2]string{{enter, "open group"}, {"s", "sort"}, {"o", "open files"}, {"[", "rewind"}, {"i", "slowdowns"}, {":", "all commands"}}
		if u := m.eng.Self(); u.RSS.OK() { // nothing until the first scan finds us
			right = []seg{{"procstream " + or(u.CPU, draw.CorePercent) + " " + th.Glyph.Dot + " " + or(u.RSS, draw.Size), m.st(th.Muted)}}
		}
	}
	if m.mo.rewind && !(m.detailsOpen && l.size != Wide) {
		pairs = [][2]string{{"[ ]", "1 s"}, {"{ }", "1 min"}}
		if !m.opts.NoMouse {
			pairs = append(pairs, [2]string{"drag", "scrub"})
		}
		pairs = append(pairs, [2]string{"esc", "back to live"})
		if l.size != Wide {
			pairs = append(pairs, [2]string{enter, "details"})
		}
	}
	switch {
	case m.help != nil:
		pairs = [][2]string{{"esc", "close"}}
	case m.palette != nil:
		pairs = [][2]string{{m.enterKey(), "run"}, {"tab", "complete"}, {or2Glyph(m.th.Glyph.Unicode, "↑ ↓", "up dn"), "choose"}, {"esc", "close"}}
	case m.kill != nil || m.action != nil || m.copy != nil || m.insp != nil || m.slow != nil:
		pairs = nil // the overlay shows its own keys
	case m.comparing:
		pairs = [][2]string{{"esc", "close"}}
	case m.tbl.follow != "" && !m.mo.rewind && !(m.detailsOpen && l.size != Wide):
		pairs = [][2]string{{"f", "unfollow"}, {"x", "kill"}, {"/", "filter"}, {"[", "rewind"}}
	case len(m.tags) > 0 && !m.mo.rewind:
		pairs = [][2]string{{"x", "kill tagged"}, {"K", "signal"}, {"r", "renice"}, {"space", "tag"}, {"esc", "untag all"}}
	case m.pending == "m":
		pairs = [][2]string{{"a-z", "name this moment"}, {"esc", "cancel"}}
	case m.pending == "'":
		pairs = [][2]string{{"a-z", "jump to mark"}, {"esc", "cancel"}}
	case m.mo.rewind && !(m.detailsOpen && l.size != Wide):
		pairs = append(pairs[:2], append([][2]string{{"n N", "spike"}, {"m", "mark"}}, pairs[2:]...)...)
	}
	// Help and quit are pinned to the right, so they never fall off a narrow screen.
	quitW := draw.KeycapWidth("q", "quit")
	helpW := draw.KeycapWidth("?", "help")
	need := 1 + helpW + 1 + quitW + 2 // the keys come first; our own usage takes what is left
	for _, p := range pairs {
		need += draw.KeycapWidth(p[0], p[1]) + 3
	}
	rw := width(right...)
	if rw+need+4 > m.w {
		rw = 0
	}
	if rw > 0 {
		m.line(c, m.w-1-rw, y, rw, right...)
		rw += 3
	}
	qx := m.w - 1 - rw - quitW
	draw.Keycap(c, qx, y, qx+quitW, "q", "quit", th)
	limit := qx - 2
	if m.help == nil {
		hx := qx - 1 - helpW
		draw.Keycap(c, hx, y, hx+helpW, "?", "help", th)
		limit = hx - 2
	}
	x := 1
	if time.Now().Before(m.note.until) { // a message takes the place of the keys for a moment
		m.line(c, x, y, limit-x, seg{m.note.text, m.bold(th.Time)})
		return
	}
	for _, p := range pairs {
		if x+draw.KeycapWidth(p[0], p[1]) > limit {
			break
		}
		x = draw.Keycap(c, x, y, limit, p[0], p[1], th)
	}
}
