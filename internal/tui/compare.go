package tui

import (
	"cmp"
	"fmt"
	"image/color"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/knnedy/procstream/internal/engine"
	"github.com/knnedy/procstream/internal/metric"
	"github.com/knnedy/procstream/internal/tui/draw"
)

// compareBack is what c compares with when not rewinding.
const compareBack = 5 * time.Minute

// appDelta is one app (processes sharing a name) at two moments.
type appDelta struct {
	name            string
	thenN, nowN     int
	thenRSS, nowRSS uint64
	thenCPU, nowCPU float64
	started, exited int
	peakRSS         uint64
}

// comparison is what changed between two moments, by app.
type comparison struct {
	from, to   engine.SystemSample
	apps       []*appDelta
	started    []*appDelta // apps with notable processes that started in between
	exited     []*appDelta
	grew, busy []*appDelta // most memory gained, most CPU gained
}

// compare builds the comparison between from and the latest moment.
func (m *Model) compare(from time.Time) comparison {
	live := m.eng.LatestSystem()
	all := m.eng.SystemHistory(live.At.Add(-m.historySpan()), live.At)
	cmpr := comparison{to: live}
	if len(all) > 0 {
		cmpr.from = all[sampleIndex(all, from)]
	}
	byName := map[string]*appDelta{}
	app := func(name string) *appDelta {
		a := byName[name]
		if a == nil {
			a = &appDelta{name: name}
			byName[name] = a
		}
		return a
	}
	if then, ok := m.eng.ProcsAt(cmpr.from.At); ok {
		for _, p := range then.Procs {
			a := app(p.Name)
			a.thenN, a.thenRSS, a.thenCPU = a.thenN+1, a.thenRSS+p.RSS, a.thenCPU+p.CPU.Or(0)
		}
	}
	for _, p := range m.eng.LatestProcs().Procs {
		a := app(p.Name)
		a.nowN, a.nowRSS, a.nowCPU = a.nowN+1, a.nowRSS+p.RSS, a.nowCPU+p.CPU.Or(0)
	}
	for _, e := range m.eng.Events(cmpr.from.At.Add(time.Nanosecond), live.At) {
		cpu, rss, ok := m.eng.Peak(e.Key)
		if !ok || (cpu < notableCPU && rss < notableRSS) {
			continue // short-lived helpers would drown the list
		}
		a := app(e.Name)
		a.peakRSS = max(a.peakRSS, rss)
		if e.Kind == engine.Started {
			a.started++
		} else {
			a.exited++
		}
	}
	for _, a := range byName {
		cmpr.apps = append(cmpr.apps, a)
		if a.started > 0 {
			cmpr.started = append(cmpr.started, a)
		}
		if a.exited > 0 {
			cmpr.exited = append(cmpr.exited, a)
		}
		if a.thenN == 0 || a.nowN == 0 {
			continue // new or gone apps are in started and exited
		}
		if a.nowRSS > a.thenRSS+16<<20 {
			cmpr.grew = append(cmpr.grew, a)
		}
		if a.nowCPU > a.thenCPU+5 {
			cmpr.busy = append(cmpr.busy, a)
		}
	}
	byPeak := func(a, b *appDelta) int {
		return cmp.Or(cmp.Compare(b.peakRSS, a.peakRSS), cmp.Compare(a.name, b.name))
	}
	slices.SortFunc(cmpr.started, byPeak)
	slices.SortFunc(cmpr.exited, byPeak)
	slices.SortFunc(cmpr.grew, func(a, b *appDelta) int {
		return cmp.Or(cmp.Compare(b.nowRSS-b.thenRSS, a.nowRSS-a.thenRSS), cmp.Compare(a.name, b.name))
	})
	slices.SortFunc(cmpr.busy, func(a, b *appDelta) int {
		return cmp.Or(cmp.Compare(b.nowCPU-b.thenCPU, a.nowCPU-a.thenCPU), cmp.Compare(a.name, b.name))
	})
	return cmpr
}

// toggleCompare opens or closes the compare overlay.
func (m *Model) toggleCompare() {
	m.comparing, m.dirty = !m.comparing, true
}

// drawCompare is the compare overlay over the dimmed screen: the system then and now,
// then what started, exited, grew and got busier, by app.
func (m *Model) drawCompare(c *draw.Canvas) {
	th, g := m.th, m.th.Glyph
	from := m.mo.live.Add(-compareBack)
	if m.mo.rewind {
		from = m.mo.at
	}
	cm := m.compare(from)
	arrow := " → "
	if !g.Unicode {
		arrow = " -> "
	}

	// Apps: two columns of short lists. New apps show what they use now; gone ones their peak.
	left := []list{
		{"STARTED", g.Started, th.OK, cm.started, func(a *appDelta) string { return count(a.started) }, func(a *appDelta) []seg {
			if a.thenN > 0 || a.nowN == 0 {
				return nil
			}
			return []seg{{draw.Bytes(float64(a.nowRSS)), m.st(th.Mem)}, {fmt.Sprintf("  %.0f%%", a.nowCPU), m.st(th.Sub)}}
		}},
		{"EXITED", g.Exited, th.Muted, cm.exited, func(a *appDelta) string { return count(a.exited) }, func(a *appDelta) []seg {
			return []seg{{"peak " + draw.Bytes(float64(a.peakRSS)), m.st(th.Muted)}}
		}},
	}
	right := []list{
		{"GREW MOST", "↗", th.Mem, cm.grew, nil, func(a *appDelta) []seg {
			return []seg{{draw.Bytes(float64(a.thenRSS)) + arrow + draw.Bytes(float64(a.nowRSS)), m.st(th.Muted)}, {"  +" + draw.Bytes(float64(a.nowRSS-a.thenRSS)), m.bold(th.Mem)}}
		}},
		{"BUSIER", g.Started, th.Time, cm.busy, nil, func(a *appDelta) []seg {
			return []seg{{fmt.Sprintf("%.0f%%", a.thenCPU) + arrow + fmt.Sprintf("%.0f%%", a.nowCPU), m.st(th.Muted)}, {fmt.Sprintf("  +%.0f%%", a.nowCPU-a.thenCPU), m.bold(th.Time)}}
		}},
	}
	if !g.Unicode {
		right[0].mark = "^"
	}

	// Size the frame to its content: system rows, then the taller column, then the key.
	sysRows := 6
	if t, ok := cm.to.SwapTotal.Get(); ok && t > 0 {
		sysRows++
	}
	maxH := m.h - 3
	per := max(1, min(6, (maxH-2-1-sysRows-1-1-1)/2-2)) // apps per list that fit
	colH := func(ls []list) int {
		h := 0
		for _, l := range ls {
			h += 2 + max(1, min(len(l.apps), per))
		}
		return h
	}
	h := min(maxH, 2+1+sysRows+1+max(colH(left), colH(right))+1)
	w := min(m.w-4, 84)
	r := draw.Rect{X: (m.w - w) / 2, Y: max(1, (m.h-1-h)/2), W: w, H: h}
	draw.Dim(c, draw.Rect{X: 0, Y: 0, W: m.w, H: m.h - 1}, th)
	c.Clear(r)
	title := []seg{{"Compare", m.bold(th.FG)}, m.sep(), {clock(cm.from.At), m.bold(th.Time)}, {strings.TrimRight(arrow, " ") + " now", m.st(th.Sub)}}
	apart := shortDur(m.mo.live.Sub(cm.from.At).Round(time.Second)) + " apart"
	draw.Panel{Border: th.Time, Fill: th.Raised, Title: dsegs(title...), Right: dsegs(seg{apart, m.st(th.Muted)})}.Draw(c, r, g)
	ir := r.Inner()
	x, iw := ir.X+2, ir.W-4
	y, bottom := ir.Y+1, ir.Y+ir.H-1

	// The system: label, then, now, change.
	cols := [4]int{0, 12, 26, 40}
	if iw < 60 {
		cols = [4]int{0, 9, 20, 31}
	}
	for i, hd := range []string{"", "then", "now", "change"} {
		m.line(c, x+cols[i], y, 14, seg{hd, m.st(th.Muted)})
	}
	y++
	sysRow := func(label string, f func(engine.SystemSample) metric.Value, show func(float64) string) {
		a, ok1 := f(cm.from).Get()
		b, ok2 := f(cm.to).Get()
		m.line(c, x, y, cols[1]-1, seg{label, m.st(th.Sub)})
		m.line(c, x+cols[1], y, cols[2]-cols[1]-1, seg{or(f(cm.from), func(metric.Value) string { return show(a) }), m.st(th.FG)})
		m.line(c, x+cols[2], y, cols[3]-cols[2]-1, seg{or(f(cm.to), func(metric.Value) string { return show(b) }), m.bold(th.FG)})
		if ok1 && ok2 {
			d, st, sign := b-a, m.bold(th.Time), "+" // more load reads warm, less reads calm
			if d < 0 {
				d, st, sign = -d, m.st(th.OK), "−"
				if !g.Unicode {
					sign = "-"
				}
			}
			text := sign + show(d)
			if show(d) == show(0) {
				text, st = "no change", m.st(th.Muted)
			}
			m.line(c, x+cols[3], y, iw-cols[3], seg{text, st})
		}
		y++
	}
	pct := func(v float64) string { return fmt.Sprintf("%.0f%%", v*100) }
	size := func(v float64) string { return draw.Bytes(v) }
	rate := func(v float64) string { return draw.Bytes(v) + "/s" }
	sysRow("CPU", func(s engine.SystemSample) metric.Value { return s.CPU }, pct)
	sysRow("memory", func(s engine.SystemSample) metric.Value { return s.MemUsed }, size)
	if sysRows > 6 {
		sysRow("swap", func(s engine.SystemSample) metric.Value { return s.SwapUsed }, size)
	}
	sysRow("network", func(s engine.SystemSample) metric.Value { return valueIf(chartValue(chartNet, s)) }, rate)
	sysRow("disk", func(s engine.SystemSample) metric.Value { return valueIf(chartValue(chartDisk, s)) }, rate)
	y++

	half := (iw - 3) / 2
	ly, ry := y, y
	for _, l := range left {
		ly = m.drawList(c, x, ly, half, per, l)
	}
	for _, l := range right {
		ry = m.drawList(c, x+half+3, ry, iw-half-3, per, l)
	}
	draw.Keycap(c, x, bottom, x+iw, "esc", "close", th)
}

// list is one section of the compare overlay.
type list struct {
	title, mark string
	col         color.Color
	apps        []*appDelta
	tag         func(*appDelta) string
	fact        func(*appDelta) []seg
}

func count(n int) string {
	if n == 1 {
		return ""
	}
	return " ×" + strconv.Itoa(n)
}

func valueIf(v float64, ok bool) metric.Value {
	if !ok || math.IsNaN(v) {
		return metric.Unavailable("no data")
	}
	return metric.Of(v)
}

// drawList draws a list's header and up to n apps from y, and returns the row after it.
func (m *Model) drawList(c *draw.Canvas, x, y, w, n int, l list) int {
	th := m.th
	m.line(c, x, y, w, seg{l.mark + " ", m.bold(l.col)}, seg{l.title, m.bold(th.Muted)})
	y++
	if len(l.apps) == 0 {
		m.line(c, x+2, y, w-2, seg{"none", m.st(th.Faint)})
		return y + 2
	}
	shown := l.apps
	if len(shown) > n {
		shown = shown[:max(0, n-1)] // the last row says how many more
	}
	for _, a := range shown {
		var fact []seg
		if l.fact != nil {
			fact = l.fact(a)
		}
		if len(fact) > 1 && w-2-width(fact...)-1 < 12 { // narrow: keep the change, drop the detail
			fact = fact[1:]
			fact[0].text = strings.TrimLeft(fact[0].text, " ")
		}
		fw := width(fact...)
		name := []seg{{a.name, m.st(th.FG)}}
		if l.tag != nil {
			name = append(name, seg{l.tag(a), m.st(th.Muted)})
		}
		m.line(c, x+2, y, w-2-fw-1, name...)
		m.line(c, x+w-fw, y, fw, fact...)
		y++
	}
	if more := len(l.apps) - len(shown); more > 0 {
		m.line(c, x+2, y, w-2, seg{fmt.Sprintf("+%d more", more), m.st(th.Muted)})
		y++
	}
	return y + 1
}
