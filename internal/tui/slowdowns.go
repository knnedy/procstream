package tui

import (
	"fmt"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/knnedy/procstream/internal/collector"
	"github.com/knnedy/procstream/internal/engine"
	"github.com/knnedy/procstream/internal/tui/draw"
)

const (
	slowEvery  = 30 * time.Second // how often a calm screen recounts the slowdowns
	slowMerge  = 15 * time.Second // averaging widens a 10 s lull to this: closer runs are one
	slowSnaps  = 20               // process snapshots read per slowdown, spread over it
	slowMainly = 0.3              // an app is named when it did at least this share of the work
)

// slowdown is one stretch of time in which a what's wrong condition held.
type slowdown struct {
	kind       diagKind
	start, end time.Time
	worstAt    time.Time // the end of its worst diagWindow
	worst      float64   // the condition's highest average; for swap, the share used
	swap       bool      // memory was fine but swap was not
	earlier    bool      // already going at the first sample kept
	now        bool      // still going when the list was read
	cause      []seg
	culprit    collector.Key
}

// slowState is the open slowdown list, read once so rows never move while choosing.
type slowState struct {
	list     []slowdown
	span     time.Duration // the history really kept so far
	cur, off int
	y0, rows int // where the rows were drawn, for the mouse
}

// slowRule is one of diagnose's conditions: the same reading, averaged unless instant.
type slowRule struct {
	kind    diagKind
	on, off float64
	swap    bool
	read    func(engine.SystemSample) (float64, bool)
}

var slowRules = []slowRule{
	{kind: diagCPU, on: cpuOn, off: cpuOff, read: func(s engine.SystemSample) (float64, bool) { return s.CPU.Get() }},
	{kind: diagMem, on: memOn, off: memOff, read: func(s engine.SystemSample) (float64, bool) { return share(s.MemUsed, s.MemTotal).Get() }},
	{kind: diagMem, on: swapOn, off: swapOff, swap: true, read: func(s engine.SystemSample) (float64, bool) { return share(s.SwapUsed, s.SwapTotal).Get() }},
	{kind: diagDisk, on: diskOn, off: diskOff, read: func(s engine.SystemSample) (float64, bool) { return chartValue(chartDisk, s) }},
	{kind: diagHot, on: hotOn, off: hotOff, read: func(s engine.SystemSample) (float64, bool) { return s.Temp.Get() }},
}

// runs finds the stretches of all in which the rule holds, oldest first.
func (r slowRule) runs(all []engine.SystemSample) []slowdown {
	var out []slowdown
	on, lo := false, 0
	for i, s := range all {
		if s.Gap {
			on, lo = false, i // nothing carries over a suspend
		}
		for s.At.Sub(all[lo].At) > diagWindow {
			lo++
		}
		from := lo
		if r.swap {
			from = i
		}
		v, ok := recent(all[from:i+1], s.At, diagWindow, r.read)
		was := on
		on = ok && (v >= r.on || (was && v >= r.off))
		if !on {
			continue
		}
		last := len(out) - 1
		if !was && (last < 0 || s.At.Sub(out[last].end) >= slowMerge || gapBetween(all[:i+1], out[last].end)) {
			out = append(out, slowdown{kind: r.kind, swap: r.swap, start: s.At, worstAt: s.At, worst: v, earlier: i == 0})
			last++
		}
		d := &out[last]
		d.end, d.now = s.At, i == len(all)-1
		if v > d.worst {
			d.worst, d.worstAt = v, s.At
		}
	}
	return out
}

// gapBetween reports a gap among the samples of upTo that are after t.
func gapBetween(upTo []engine.SystemSample, t time.Time) bool {
	for i := len(upTo) - 1; i >= 0 && upTo[i].At.After(t); i-- {
		if upTo[i].Gap {
			return true
		}
	}
	return false
}

// findSlowdowns lists every slowdown in all, newest first. Swap during full memory and heat
// during a busy CPU are the same trouble, not a second row.
func findSlowdowns(all []engine.SystemSample) []slowdown {
	var out []slowdown
	for _, r := range slowRules {
		for _, d := range r.runs(all) {
			if (r.swap || r.kind == diagHot) && slices.ContainsFunc(out, func(o slowdown) bool {
				return (o.kind == diagMem) == r.swap && (o.kind == diagCPU) != r.swap && !o.start.After(d.end) && !d.start.After(o.end)
			}) {
				continue
			}
			out = append(out, d)
		}
	}
	slices.SortStableFunc(out, func(a, b slowdown) int { return b.start.Compare(a.start) })
	return out
}

// appWork is what one app did over a slowdown, summed over the snapshots read.
type appWork struct {
	cpu, disk float64
	key       collector.Key // its top process, at the snapshot where it was seen last
}

// blame fills in what a slowdown was mainly caused by, or says that nothing stands out.
func (m *Model) blame(d *slowdown, all []engine.SystemSample) {
	th := m.th
	say := func(s string) { d.cause = []seg{{s, m.st(th.Muted)}} }
	name := func(app, what string) {
		d.cause = []seg{{app, m.bold(th.FG)}, m.sep(), {what, m.st(th.Sub)}}
	}
	if d.kind == diagMem { // memory is a level, not work: judge its worst moment, as the line does
		snap, ok := m.eng.ProcsAt(d.worstAt)
		if !ok {
			say("not recorded")
			return
		}
		fams := families(snap.Procs, m.eng.Growth(d.worstAt))
		if f := top(fams, func(f *family) float64 { return f.growth }); f != nil && f.growth > 0 {
			d.culprit = f.root.Key
			name(f.root.Name, "grew "+draw.Bytes(f.growth))
		} else if f := top(fams, func(f *family) float64 { return float64(f.rss) }); f != nil {
			d.culprit = f.root.Key
			name(f.root.Name, "held "+draw.Bytes(float64(f.rss)))
		}
		return
	}
	apps, n := map[string]*appWork{}, 0
	step := max(m.procEvery(), d.end.Sub(d.start)/slowSnaps)
	var last time.Time
	for t := d.start; !t.After(d.end); t = t.Add(step) {
		snap, ok := m.eng.ProcsAt(t)
		if !ok || !snap.At.After(last) {
			continue
		}
		last, n = snap.At, n+1
		for _, f := range families(snap.Procs, nil) {
			a := apps[f.root.Name]
			if a == nil {
				a = &appWork{}
				apps[f.root.Name] = a
			}
			a.cpu, a.disk = a.cpu+f.cpu, a.disk+f.disk
			if a.key == (collector.Key{}) || f.root.Key.PID == a.key.PID || !snap.At.After(d.worstAt) {
				a.key = f.root.Key
			}
		}
	}
	if n == 0 {
		say("not recorded")
		return
	}
	var total, busy float64 // the machine's own average over the slowdown
	count, cores := 0.0, 1
	for _, s := range all {
		if !s.At.Before(d.start) && !s.At.After(d.end) {
			v, _ := chartValue(chartDisk, s)
			total, busy, count, cores = total+v, busy+s.CPU.Or(0), count+1, max(cores, len(s.Cores))
		}
	}
	total, busy = total/count, busy/count
	work := func(a *appWork) float64 { return a.cpu / 100 / float64(n) }
	whole := busy * float64(cores)
	if d.kind == diagDisk {
		work = func(a *appWork) float64 { return a.disk / float64(n) }
		whole = total
	}
	var best string
	seen := 0.0
	for app, a := range apps {
		seen += work(a)
		if best == "" || work(a) > work(apps[best]) || (work(a) == work(apps[best]) && app < best) {
			best = app
		}
	}
	switch {
	case d.kind == diagDisk && !ioIsDisk:
		say("not visible by app")
	case best != "" && whole > 0 && work(apps[best]) >= slowMainly*whole && (d.kind == diagDisk || work(apps[best])*100 >= diagMinFamilyCPU):
		d.culprit = apps[best].key
		if d.kind == diagDisk {
			name(best, draw.Bytes(work(apps[best]))+"/s")
		} else {
			name(best, fmt.Sprintf("%.1f of %d cores", work(apps[best]), cores))
		}
	case d.kind == diagDisk && seen < whole/2:
		say("not visible by app")
	default:
		say("spread over many processes")
	}
}

// slowSeen is the last count of slowdowns, for the calm line.
type slowSeen struct {
	at   time.Time
	n    int
	kept time.Duration // the history it covers
}

// slowCount is how many slowdowns the history holds, recounted every slowEvery at most.
func (m *Model) slowCount(now time.Time) (int, time.Duration) {
	c := &m.slowSeen
	if m.mo.rewind {
		return 0, 0
	}
	if d := now.Sub(c.at); c.at.IsZero() || d < 0 || d >= slowEvery {
		all := m.eng.SystemHistory(now.Add(-m.historySpan()), now)
		*c = slowSeen{at: now, n: len(findSlowdowns(all))}
		if len(all) > 0 {
			c.kept = now.Sub(all[0].At).Round(time.Minute)
		}
	}
	return c.n, c.kept
}

// openSlowdowns reads the whole history once and opens the list.
func (m *Model) openSlowdowns() {
	live := m.eng.LatestSystem().At
	all := m.eng.SystemHistory(live.Add(-m.historySpan()), live)
	st := &slowState{list: findSlowdowns(all)}
	if len(all) > 0 {
		st.span = live.Sub(all[0].At).Round(time.Minute)
	}
	for i := range st.list {
		m.blame(&st.list[i], all)
	}
	m.slow, m.dirty = st, true
}

// slowKey handles a key while the list is open.
func (m *Model) slowKey(k tea.KeyPressMsg) {
	st := m.slow
	switch k.String() {
	case "esc", "q", "i":
		m.slow = nil
	case "j", "down":
		st.move(1)
	case "k", "up":
		st.move(-1)
	case "g", "home":
		st.move(-len(st.list))
	case "G", "end":
		st.move(len(st.list))
	case "enter":
		m.goSlowdown(st.cur)
	}
	m.dirty = true
}

func (st *slowState) move(n int) { st.cur = max(0, min(len(st.list)-1, st.cur+n)) }

// slowClick rewinds to the row under the mouse.
func (m *Model) slowClick(x, y int) {
	st := m.slow
	r := m.slowRect()
	if i := st.off + y - st.y0; x >= r.X && x < r.X+r.W && y >= st.y0 && y < st.y0+st.rows && i < len(st.list) {
		m.goSlowdown(i)
	}
}

// goSlowdown closes the list, moves the cursor to the slowdown's worst moment and selects
// the app behind it.
func (m *Model) goSlowdown(i int) {
	if i < 0 || i >= len(m.slow.list) {
		return
	}
	d := m.slow.list[i]
	m.slow = nil
	m.rewindTo(d.worstAt)
	if d.culprit != (collector.Key{}) {
		m.render() // build that moment's rows, to select among them
		m.selectKey(d.culprit)
	}
	m.dirty = true
}

// slowRect is the list's frame: sized to its rows, within the screen.
func (m *Model) slowRect() draw.Rect {
	w, h := min(m.w-4, 78), min(m.h-3, max(1, len(m.slow.list))+6)
	return draw.Rect{X: (m.w - w) / 2, Y: max(1, (m.h-1-h)/2), W: w, H: h}
}

// slowTag is a slowdown's kind, hue and worst reading.
func (m *Model) slowTag(d slowdown) (string, seg, string) {
	th := m.th
	switch d.kind {
	case diagMem:
		if d.swap {
			return "SWAP", seg{st: m.bold(th.Mem)}, fmt.Sprintf("%.0f%%", d.worst*100)
		}
		return "MEM", seg{st: m.bold(th.Mem)}, fmt.Sprintf("%.0f%%", d.worst*100)
	case diagDisk:
		return "DISK", seg{st: m.bold(th.Disk)}, draw.Bytes(d.worst) + "/s"
	case diagHot:
		return "HOT", seg{st: m.bold(m.tempColor(d.worst))}, m.degrees(d.worst)
	}
	return "CPU", seg{st: m.bold(th.Accent)}, fmt.Sprintf("%.0f%%", d.worst*100)
}

// drawSlowdowns draws the list over the dimmed screen.
func (m *Model) drawSlowdowns(c *draw.Canvas) {
	th, g, st := m.th, m.th.Glyph, m.slow
	r := m.slowRect()
	draw.Dim(c, draw.Rect{X: 0, Y: 0, W: m.w, H: m.h - 1}, th)
	c.Clear(r)
	title := []seg{{"Slowdowns", m.bold(th.FG)}, m.sep(), {"last " + span(st.span), m.st(th.Muted)}}
	var right []seg
	if n := len(st.list); n > 0 {
		right = []seg{{fmt.Sprintf("%d found", n), m.st(th.Muted)}}
	}
	draw.Panel{Border: th.Accent, Fill: th.Raised, Title: dsegs(title...), Right: dsegs(right...)}.Draw(c, r, g)
	ir := r.Inner()
	x, w, bottom := ir.X+1, ir.W-2, ir.Y+ir.H-1
	if len(st.list) == 0 {
		m.line(c, x+2, ir.Y+2, w-2, seg{"nothing slowed this machine in the last " + span(st.span), m.st(th.Sub)})
		draw.Keycap(c, x, bottom, x+w, "esc", "close", th)
		return
	}
	cols := [6]int{2, 12, 19, 26, 32, 44} // started, lasted, now, what, worst, mainly
	for i, hd := range []string{"STARTED", "LASTED", "", "WHAT", "WORST", "MAINLY"} {
		m.line(c, x+cols[i], ir.Y+1, 10, seg{hd, m.st(th.Muted)})
	}
	st.y0, st.rows = ir.Y+2, max(1, bottom-1-(ir.Y+2))
	st.off = max(0, min(st.off, len(st.list)-st.rows), st.cur-st.rows+1)
	st.off = min(st.off, st.cur)
	for i := 0; i < st.rows && st.off+i < len(st.list); i++ {
		d, y := st.list[st.off+i], st.y0+i
		text := m.st(th.Sub)
		if st.off+i == st.cur {
			m.line(c, x, y, 1, seg{g.Select, m.st(m.pick())})
			text = m.bold(th.FG)
		}
		started, lasted := clock(d.start), shortDur(d.end.Sub(d.start))
		if d.earlier {
			started, lasted = "earlier", lasted+"+"
		}
		m.line(c, x+cols[0], y, 9, seg{started, text})
		m.line(c, x+cols[1], y, 7, seg{lasted, m.st(th.Sub)})
		if d.now {
			m.line(c, x+cols[2], y, 6, seg{g.Live + " now", m.st(th.Time)})
		}
		tag, hue, worst := m.slowTag(d)
		m.line(c, x+cols[3], y, 5, seg{tag, hue.st})
		m.line(c, x+cols[4], y, 11, seg{worst, m.bold(th.FG)})
		m.line(c, x+cols[5], y, w-cols[5], d.cause...)
	}
	kx := x
	for _, p := range [][2]string{{"enter", "rewind there"}, {"j k", "choose"}, {"esc", "close"}} {
		draw.Keycap(c, kx, bottom, x+w, p[0], p[1], th)
		kx += draw.KeycapWidth(p[0], p[1]) + 3
	}
}
