package tui

import (
	"fmt"
	"image/color"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/knnedy/procstream/internal/collector"
	"github.com/knnedy/procstream/internal/engine"
	"github.com/knnedy/procstream/internal/metric"
	"github.com/knnedy/procstream/internal/tui/draw"
)

// procSpan is how far back the process sparklines reach (table and details).
const procSpan = 2 * time.Minute

// detailsWidth is the details panel's width: a third of the screen, 44 to 54 columns.
func detailsWidth(w int) int { return min(54, max(44, w*54/160)) }

// bucket spreads points over cells covering span back from now, keeping each cell's highest.
func bucket(pts []engine.Point, cells int, span time.Duration, now time.Time) []float64 {
	out := make([]float64, cells)
	for i := range out {
		out[i] = math.NaN()
	}
	per := float64(span) / float64(cells)
	for _, p := range pts {
		v, ok := p.Value.Get()
		col := cells - 1 - int(float64(now.Sub(p.At))/per)
		if !ok || col < 0 || col >= cells {
			continue
		}
		if math.IsNaN(out[col]) || v > out[col] {
			out[col] = v
		}
	}
	return out
}

// addInto sums b into a cell by cell; a cell stays NaN only if both are.
func addInto(a, b []float64) {
	for i := range a {
		if !math.IsNaN(b[i]) {
			a[i] = nz(a[i]) + b[i]
		}
	}
}

// detailSeries is memberSeries for a sparkline of w cells: never finer than one sample per
// cell (which would leave every other cell empty), stretched back to w.
func (m *Model) detailSeries(r row, w int, now time.Time, read func(engine.ProcSample) []engine.Point) []float64 {
	cells := min(w, int(procSpan/m.procEvery()))
	vals := m.memberSeries(r, cells, now, read)
	out := make([]float64, w)
	for i := range out {
		out[i] = vals[i*cells/w]
	}
	return out
}

// memberSeries is the summed history of a row's processes, one value per cell.
func (m *Model) memberSeries(r row, cells int, now time.Time, read func(engine.ProcSample) []engine.Point) []float64 {
	sum := make([]float64, cells)
	for i := range sum {
		sum[i] = math.NaN()
	}
	for _, p := range r.members {
		addInto(sum, bucket(read(p), cells, procSpan, now))
	}
	return sum
}

// drawDetails is the panel at the right of the process list: what the selected row is,
// its CPU and memory over the last minutes, a few facts and the recent activity.
func (m *Model) drawDetails(c *draw.Canvas, r draw.Rect) {
	th, g := m.th, m.th.Glyph
	snap := m.mo.procs
	now := snap.At
	sel := indexOf(m.tbl.rows, m.tbl.sel)
	var title []seg
	var cur row
	if sel >= 0 {
		cur = m.tbl.rows[sel]
		title = []seg{{cur.name, m.bold(th.FG)}, m.sep(), {strconv.Itoa(int(cur.key.PID)), m.st(th.Muted)}}
		if cur.group {
			title[2].text = strconv.Itoa(cur.count) + " processes"
		}
	} else {
		title = []seg{{"Details", m.bold(th.FG)}}
	}
	draw.Panel{Border: m.pick(), Fill: th.Raised, Title: dsegs(title...)}.Draw(c, r, g)
	ir := r.Inner()
	x, w := ir.X+2, ir.W-4
	if w < 20 || ir.H < 8 {
		return
	}
	bottom := ir.Y + ir.H
	if sel < 0 {
		m.line(c, x, ir.Y+1, w, seg{"Nothing selected. ", m.st(th.Muted)}, seg{"j", m.st(th.Accent)}, seg{" / ", m.st(th.Muted)}, seg{"k", m.st(th.Accent)}, seg{" pick a process.", m.st(th.Muted)})
		return
	}
	y := ir.Y + 1

	// Name and command.
	name := []seg{{cur.name, m.bold(th.FG)}}
	if cur.exited {
		name = append(name, seg{"  exited", m.st(th.Time)})
	} else if m.gone(cur) {
		gone := "  gone now"
		if t, ok := m.exitedAt(cur.key); ok && !cur.group {
			gone = "  exited " + clock(t)
		}
		name = append(name, seg{gone, m.bold(th.Time)})
	}
	m.line(c, x, y, w, name...)
	cmd := cur.cmd
	if cur.group && len(cur.members) > 0 {
		cmd = cur.members[0].Cmd
	}
	m.line(c, x, y+1, w, seg{cmd, m.st(th.Muted)})
	gap := 1
	if ir.H < 14 { // a short panel drops its spacer rows before anything else
		gap = 0
	}
	y += 2 + gap
	if y+2 > bottom-1 {
		return
	}

	// CPU and memory, each a value, a fact and a sparkline.
	cpu := m.detailSeries(cur, w, now, func(p engine.ProcSample) []engine.Point {
		return m.eng.ProcCPU(p.Key, now.Add(-procSpan), now)
	})
	cpuVal := "n/a"
	if len(cur.members) > 0 && warming(cur.members[0].CPU) {
		cpuVal = "…" // a first sample has nothing to compare with yet
	}
	if !math.IsNaN(cur.cpu) {
		cpuVal = draw.CorePercent(metric.Of(cur.cpu))
	}
	cpuCol := th.CPU(min(1, nz(cur.cpu)/100))
	cpuFact := seg{coresFact(cur.cpu), m.st(th.Muted)}
	if m.mo.rewind { // the numbers are the cursor's, so say when
		cpuFact = seg{"at " + clock(now), m.st(th.Time)}
	}
	m.metricLine(c, x, y, w, "CPU", seg{cpuVal, m.bold(cpuCol)}, cpuFact)
	m.detailSpark(c, x, y+1, w, cpu, func(v float64) float64 { return sparkLevel(v) }, cpuCol)
	y += 2 + gap
	if y+2 > bottom-1 {
		m.detailKeys(c, x, w, bottom-1)
		return
	}

	mem := m.detailSeries(cur, w, now, func(p engine.ProcSample) []engine.Point {
		return m.eng.ProcRSS(p.Key, now.Add(-procSpan), now)
	})
	memFact := seg{"", m.st(th.Muted)}
	if g := m.tbl.v.growthOf(cur); g > 0 {
		memFact = seg{"grew +" + draw.Bytes(g) + " in 10 min", m.bold(th.Time)}
	} else if !cur.group {
		if _, pk, ok := m.eng.Peak(cur.key); ok {
			memFact.text = "peak " + draw.Bytes(float64(pk))
		}
	} else if t, ok := m.mo.sys.MemTotal.Get(); ok && t > 0 {
		memFact.text = fmt.Sprintf("%.1f%% of memory", float64(cur.rss)/t*100)
	}
	top := math.Max(peak(mem), 1)
	m.metricLine(c, x, y, w, "MEM", seg{draw.Bytes(float64(cur.rss)), m.bold(th.Mem)}, memFact)
	m.detailSpark(c, x, y+1, w, mem, func(v float64) float64 { return 0.15 + 0.85*v/top }, th.Mem)
	y += 3 + gap

	// Facts, then the activity feed anchored to the bottom with the keys under it.
	facts := m.detailFacts(cur, snap, now)
	events := m.activity(now)
	keysY := bottom - 1
	room := keysY - y - len(facts) - 2 // rows left for the activity header and events
	nev := min(len(events), max(0, room-1), 6)
	if m.mo.rewind { // the whole history, with the cursor's moment marked among it
		events, nev = m.rewindActivity(min(max(0, room-1), 6))
	}
	if room < 2 {
		facts = facts[:max(0, min(len(facts), keysY-y-1))]
	}
	for i, f := range facts {
		val := m.st(th.Sub)
		switch f[1] {
		case "zombie", "stopped", "waiting on disk": // worth noticing: the process is not progressing
			val = m.bold(th.Time)
		case "n/a":
			val = m.st(th.Muted)
		}
		m.line(c, x, y+i, w, seg{fmt.Sprintf("%-10s", f[0]), m.st(th.Muted)}, seg{f[1], val})
	}
	if nev > 0 {
		ay := keysY - 1 - nev
		hx := m.line(c, x, ay, w, seg{"ACTIVITY ", m.bold(th.Muted)})
		for xx := hx; xx < x+w; xx++ {
			c.Set(xx, ay, g.H, m.st(th.Border))
		}
		for i, e := range events[:nev] {
			m.drawEvent(c, x, ay+1+i, w, e)
		}
	}
	m.detailKeys(c, x, w, keysY)
}

func (m *Model) detailKeys(c *draw.Canvas, x, w, y int) {
	for _, k := range [][2]string{{"x", "kill"}, {"r", "renice"}, {"K", "signal"}, {"t", "tree"}} {
		x = draw.Keycap(c, x, y, x+w, k[0], k[1], m.th)
	}
}

// metricLine is "CPU  98.0%      one full core".
func (m *Model) metricLine(c *draw.Canvas, x, y, w int, label string, val, fact seg) {
	m.line(c, x, y, 5, seg{label, m.st(m.th.Muted)})
	m.line(c, x+5, y, 11, val)
	m.line(c, x+16, y, w-16, fact)
}

// detailSpark draws a sparkline with faint dots where the process was not yet running.
func (m *Model) detailSpark(c *draw.Canvas, x, y, w int, vals []float64, level func(float64) float64, col color.Color) {
	th := m.th
	lv := make([]float64, len(vals))
	for i, v := range vals {
		lv[i] = math.NaN()
		if math.IsNaN(v) {
			c.Set(x+i, y, th.Glyph.Dot, m.st(th.Faint))
			continue
		}
		lv[i] = math.Max(0.13, nz(level(v))) // running but idle still shows a floor
	}
	draw.Spark(c, x, y, w, lv, th.Glyph, func(float64) color.Color { return col })
}

// coresFact says CPU in cores, the way people think about it.
func coresFact(v float64) string {
	switch {
	case math.IsNaN(v):
		return ""
	case v < 1:
		return "idle"
	case v < 90:
		return fmt.Sprintf("%.0f%% of one core", v)
	case v <= 110:
		return "one full core"
	}
	return fmt.Sprintf("%.1f cores", v/100)
}

func (m *Model) detailFacts(r row, snap engine.ProcSnapshot, now time.Time) [][2]string {
	dot := " " + m.th.Glyph.Dot + " "
	var out [][2]string
	user := r.user
	if user == "" {
		user = "n/a"
	}
	out = append(out, [2]string{"user", user})
	if r.group {
		out = append(out, [2]string{"processes", strconv.Itoa(r.count)})
	}
	out = append(out, [2]string{"threads", strconv.Itoa(int(r.threads))})
	if d := m.diskFact(r); d != "" {
		out = append(out, [2]string{ioLabel(), d})
	}
	if svc := sharedService(r.members); svc != "" {
		kind := " (system)"
		if r.members[0].UserService {
			kind = " (user)"
		}
		out = append(out, [2]string{"service", svc + kind})
	}
	if ctr := sharedContainer(r.members); ctr != "" {
		out = append(out, [2]string{"container", ctr})
	}
	start := r.key.Start
	ppid := int32(-1)
	if len(r.members) > 0 {
		ppid = r.members[0].PPID
		for _, p := range r.members { // a group started when its oldest member did
			if p.Key.Start < start || start == 0 {
				start = p.Key.Start
			}
		}
	}
	if start > 0 {
		t := time.UnixMilli(start)
		label := "started"
		if r.group {
			label = "oldest"
		}
		out = append(out, [2]string{label, t.Format("15:04:05") + dot + draw.Ago(now.Sub(t))})
	}
	if !r.group && len(r.members) > 0 {
		st := "n/a"
		if s := r.members[0].State; s != collector.StateUnknown {
			st = s.String()
		}
		out = append(out, [2]string{"state", st})
	}
	if !r.group && ppid > 0 {
		parent := strconv.Itoa(int(ppid))
		for _, p := range snap.Procs {
			if p.Key.PID == ppid {
				parent = p.Name + dot + parent
				break
			}
		}
		out = append(out, [2]string{"parent", parent})
	}
	if !r.group && m.ports.key == r.key && len(m.ports.ports) > 0 && !m.mo.rewind { // what it listens on now
		ps := make([]string, len(m.ports.ports))
		for i, p := range m.ports.ports {
			ps[i] = strconv.FormatUint(uint64(p), 10)
		}
		out = append(out, [2]string{"listens", strings.Join(ps, ", ")})
	}
	return out
}

// activity is the notable starts and exits of the whole history, newest first.
func (m *Model) activity(now time.Time) []engine.Event {
	var out []engine.Event
	for _, e := range m.eng.Events(now.Add(-m.historySpan()), now) {
		if cpu, rss, ok := m.eng.Peak(e.Key); ok && (cpu >= notableCPU || rss >= notableRSS) {
			out = append(out, e)
		}
	}
	slices.Reverse(out)
	return out
}

// here marks the cursor's moment in the activity feed.
const here engine.EventKind = -1

// rewindActivity is the feed around the cursor: every notable event, newest first, with
// "you are here" placed among them and kept in view.
func (m *Model) rewindActivity(rows int) ([]engine.Event, int) {
	all := m.activity(m.mo.live)
	p := sort.Search(len(all), func(i int) bool { return !all[i].At.After(m.mo.at) })
	all = slices.Insert(all, p, engine.Event{Kind: here, At: m.mo.at})
	if rows <= 0 {
		return nil, 0
	}
	start := max(0, min(p-rows/2, len(all)-rows))
	out := all[start:min(len(all), start+rows)]
	return out, len(out)
}

func (m *Model) drawEvent(c *draw.Canvas, x, y, w int, e engine.Event) {
	th, g := m.th, m.th.Glyph
	if e.Kind == here {
		m.line(c, x, y, w, seg{clock(e.At) + " ", m.bold(th.Time)}, seg{g.Live + " you are here", m.bold(th.Time)})
		return
	}
	mark, markCol, verb := g.Started, th.OK, " started"
	if e.Kind != engine.Started {
		mark, markCol, verb = g.Exited, th.Muted, " exited"
	}
	fact := ""
	if cpu, rss, ok := m.eng.Peak(e.Key); ok {
		if e.Kind == engine.Started && cpu >= notableCPU {
			fact = fmt.Sprintf("%.0f%%", cpu)
		} else if rss >= notableRSS {
			fact = "peak " + draw.Bytes(float64(rss))
		} else {
			fact = fmt.Sprintf("peak %.0f%%", cpu)
		}
	}
	fw := len([]rune(fact))
	m.line(c, x, y, w-fw-1, seg{e.At.Local().Format("15:04:05") + " ", m.st(th.Muted)}, seg{mark + " ", m.st(markCol)}, seg{e.Name, m.st(th.FG)}, seg{verb, m.st(th.Muted)})
	m.line(c, x+w-fw, y, fw, seg{fact, m.st(th.Sub)})
}

func (m *Model) enterKey() string {
	if m.th.Glyph.Unicode {
		return "⏎"
	}
	return "enter"
}

// diskFact is "read 3.1 MiB/s · write 12 MiB/s", "idle", or why it cannot be read.
func (m *Model) diskFact(r row) string {
	var rd, wr float64
	n, why := 0, ""
	for _, p := range r.members {
		a, ok1 := p.DiskRead.Get()
		b, ok2 := p.DiskWrite.Get()
		if !ok1 || !ok2 {
			if why == "" {
				why = p.DiskRead.Reason()
			}
			continue
		}
		rd, wr, n = rd+a, wr+b, n+1
	}
	if n == 0 {
		if why == "" || why == "warming up" {
			return ""
		}
		return "n/a: " + why
	}
	out := "idle"
	if rd+wr >= 1024 {
		out = "read " + draw.Bytes(rd) + "/s " + m.th.Glyph.Dot + " write " + draw.Bytes(wr) + "/s"
	}
	if n < len(r.members) {
		out += fmt.Sprintf(" (%d of %d readable)", n, len(r.members))
	}
	return out
}

// sharedContainer is the container every member runs in, or "" when they differ or none.
func sharedContainer(ps []engine.ProcSample) string {
	c := ""
	for i, p := range ps {
		if p.Container == "" || (i > 0 && p.Container != c) {
			return ""
		}
		c = p.Container
	}
	return c
}
