package tui

import (
	"fmt"
	"image/color"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/knnedy/procstream/internal/collector"
	"github.com/knnedy/procstream/internal/engine"
	"github.com/knnedy/procstream/internal/tui/draw"
)

// exitedFor is how long a selected process that exited stays visible, muted.
const exitedFor = 2 * time.Second

// procEvery is the process sampling interval: one history cell per scan.
const procEvery = 2 * time.Second

// tableState is the process table's state across frames.
type tableState struct {
	v         view
	sel       string // selected row id; follows the process, never the row index
	off       int    // first visible row
	filtering bool   // typing into the filter
	rows      []row  // rows as last drawn, for keys and mouse
	viewMoved bool   // the user changed the view, so a missing row was not an exit

	ghost      *row // the selected process that just exited
	ghostAt    int
	ghostUntil time.Time

	bodyY, bodyH int // where rows were drawn, for the mouse
}

func newTableState() tableState {
	return tableState{v: view{group: true, sort: byCPU, desc: true, expanded: map[string]bool{}, me: currentUser()}}
}

// column is one table column; right-aligned columns hold numbers.
type column struct {
	title string
	w     int
	right bool
	cell  func(r row) []seg
}

func (m *Model) columns(l layout, width int) []column {
	th := m.th
	g := th.Glyph
	pid := column{"PID", 7, true, func(r row) []seg {
		if r.group {
			gl := g.Collapsed
			if r.open {
				gl = g.Expanded
			}
			return []seg{{gl, m.st(th.Muted)}}
		}
		return []seg{{strconv.Itoa(int(r.key.PID)), m.st(th.Muted)}}
	}}
	name := column{"NAME", 18, false, func(r row) []seg {
		s := []seg{{r.prefix, m.st(th.Faint)}, {r.name, m.st(th.FG)}}
		if r.group {
			s[1].st = m.bold(th.FG)
			s = append(s, seg{"  " + strconv.Itoa(r.count), m.st(th.Muted)})
		}
		return s
	}}
	usr := column{"USER", 10, false, func(r row) []seg {
		st := m.st(th.Sub)
		if r.risky { // kill needs a typed confirmation
			st = m.st(th.Time)
		}
		return []seg{{r.user, st}}
	}}
	thr := column{"THR", 5, true, func(r row) []seg { return []seg{{strconv.Itoa(int(r.threads)), m.st(th.Sub)}} }}
	mem := column{"MEM", 8, true, func(r row) []seg { return []seg{{draw.Bytes(float64(r.rss)), m.st(th.FG)}} }}
	cpu := column{"CPU%", 7, true, func(r row) []seg {
		if math.IsNaN(r.cpu) {
			return []seg{{"…", m.st(th.Muted)}}
		}
		return []seg{{fmt.Sprintf("%.1f", r.cpu), m.st(m.cpuColor(r.cpu))}}
	}}
	histW := 10
	if l.size == Wide {
		histW = 20
	}
	hist := column{"", histW, false, nil} // drawn as a sparkline, not text
	cmd := column{"COMMAND", 0, false, func(r row) []seg {
		c := r.cmd
		if c == "" {
			c = "[" + r.name + "]" // kernel threads, and processes we may not read
		}
		return []seg{{c, m.st(th.Sub)}}
	}}
	cols := []column{pid, name, mem, cpu, hist}
	flex := 1 // NAME takes the slack in compact; COMMAND does in wide
	if l.size == Wide {
		cols = []column{pid, name, usr, thr, mem, cpu, hist, cmd}
		flex = len(cols) - 1
	}
	fixed := len(cols) * 2
	for _, c := range cols {
		fixed += c.w
	}
	cols[flex].w = max(cols[flex].w, width-fixed+cols[flex].w)
	return cols
}

// cpuColor follows DESIGN.md: muted under 1%, plain to 10%, warming above.
func (m *Model) cpuColor(v float64) color.Color {
	switch {
	case v < 1:
		return m.th.Muted
	case v <= 10:
		return m.th.FG
	}
	return m.th.CPU(0.25 + 0.75*min(1, (v-10)/90))
}

// refreshRows rebuilds the rows and keeps the selection on the same process. A selected
// process that exits stays, muted, for exitedFor; then the selection moves to its neighbour.
func (m *Model) refreshRows(procs []engine.ProcSample, now time.Time) []row {
	t := &m.tbl
	t.v.glyph = m.th.Glyph
	rows := buildRows(procs, t.v)
	idx := indexOf(rows, t.sel)
	switch {
	case idx >= 0:
		t.ghost = nil
	case t.sel == "":
	case t.ghost != nil && t.ghost.id == t.sel:
		if now.Before(t.ghostUntil) {
			at := min(t.ghostAt, len(rows))
			rows = append(rows[:at], append([]row{*t.ghost}, rows[at:]...)...)
			idx = at
		} else {
			idx = min(t.ghostAt, len(rows)-1)
			t.ghost = nil
		}
	case !t.viewMoved && strings.HasPrefix(t.sel, "p:"):
		if prev := indexOf(t.rows, t.sel); prev >= 0 {
			g := t.rows[prev]
			g.exited = true
			t.ghost, t.ghostAt, t.ghostUntil = &g, min(prev, len(rows)), now.Add(exitedFor)
			at := t.ghostAt
			rows = append(rows[:at], append([]row{g}, rows[at:]...)...)
			idx = at
		}
	default:
		idx = m.resolve(rows, t.sel)
	}
	if idx < 0 && len(rows) > 0 {
		idx = 0
	}
	t.sel = ""
	if idx >= 0 && idx < len(rows) {
		t.sel = rows[idx].id
	}
	t.rows, t.viewMoved = rows, false
	return rows
}

func matching(procs []engine.ProcSample, f string) int {
	n := 0
	for _, p := range procs {
		if matches(p, f) {
			n++
		}
	}
	return n
}

func indexOf(rows []row, id string) int {
	for i, r := range rows {
		if r.id == id {
			return i
		}
	}
	return -1
}

// resolve finds where a selection went after a view change: a process into its group,
// a group onto its busiest member.
func (m *Model) resolve(rows []row, id string) int {
	for i, r := range rows {
		for _, p := range r.members {
			if procID(p.Key) == id || (strings.HasPrefix(id, "g:") && "g:"+p.Name == id) {
				return i
			}
		}
	}
	return -1
}

func (m *Model) selIndex() int { return indexOf(m.tbl.rows, m.tbl.sel) }

// moveSel moves the selection by d rows, clamped to the table.
func (m *Model) moveSel(d int) {
	t := &m.tbl
	if len(t.rows) == 0 {
		return
	}
	i := max(0, min(len(t.rows)-1, m.selIndex()+d))
	t.sel = t.rows[i].id
	m.dirty = true
}

func (m *Model) drawTable(c *draw.Canvas, l layout, y, bottom int) {
	th, t := m.th, &m.tbl
	snap := m.eng.LatestProcs()
	rows := m.refreshRows(snap.Procs, time.Now())

	if l.size == Wide || t.filtering || t.v.filter != "" {
		m.drawTableTitle(c, l, y, matching(snap.Procs, t.v.filter), len(snap.Procs))
		y++
	}
	// Body rows and scrolling.
	t.bodyY, t.bodyH = y+1, max(0, bottom-y-1)
	sel := indexOf(rows, t.sel)
	if sel >= 0 {
		if sel < t.off {
			t.off = sel
		}
		if sel >= t.off+t.bodyH {
			t.off = sel - t.bodyH + 1
		}
	}
	t.off = max(0, min(t.off, len(rows)-t.bodyH))
	visible := rows[t.off:min(len(rows), t.off+t.bodyH)]

	spark := m.sparks(visible, l, snap.At)
	cols := m.columns(l, m.w-2)
	x := 1
	for _, col := range cols {
		title, st := col.title, m.st(th.Muted)
		if title != "" && title == t.v.sort.title() {
			arrow := th.Glyph.SortAsc
			if t.v.desc {
				arrow = th.Glyph.SortDesc
			}
			title, st = title+arrow, m.st(th.Accent)
		}
		if col.right {
			c.TextRight(x, y, col.w, title, st, "")
		} else {
			c.Text(x, y, col.w, title, st, "")
		}
		x += col.w + 2
	}
	y++
	for i, r := range visible {
		m.drawRow(c, cols, y+i, r, spark[r.id], t.off+i == sel)
	}
	if len(rows) == 0 && t.v.filter != "" {
		m.line(c, 1, y, m.w-2, seg{"no process matches \"" + t.v.filter + "\"", m.st(th.Muted)}, seg{"  esc", m.st(th.Accent)}, seg{" clears it", m.st(th.Muted)})
	}
}

func (m *Model) drawTableTitle(c *draw.Canvas, l layout, y, shown, total int) {
	th, t := m.th, &m.tbl
	count := strconv.Itoa(total)
	if t.v.filter != "" {
		count = fmt.Sprintf("%d of %d", shown, total)
	}
	mode := "grouped by app"
	switch {
	case t.v.tree:
		mode = "tree"
	case !t.v.group:
		mode = "every process"
	}
	segs := []seg{{"Processes", m.bold(th.FG)}, m.sep(), {count, m.st(th.Muted)}, m.sep(), {mode, m.st(th.Muted)}}
	if t.filtering || t.v.filter != "" {
		cursor := ""
		if t.filtering {
			cursor = th.Glyph.Select
		}
		segs = append(segs, m.sep(), seg{"/ ", m.st(th.Accent)}, seg{t.v.filter, m.st(th.FG)}, seg{cursor, m.st(th.Accent)})
	}
	m.line(c, 1, y, m.w-2, segs...)

	var hint []seg
	switch {
	case t.filtering:
		hint = append(m.key("enter", "keep"), append([]seg{m.sep()}, m.key("esc", "clear")...)...)
	case l.size == Wide:
		g := "group"
		if t.v.group && !t.v.tree {
			g = "ungroup"
		}
		hint = append(m.key("a", g), append([]seg{m.sep()}, m.key("t", "tree")...)...)
		hint = append(hint, append([]seg{m.sep()}, m.key("/", "filter")...)...)
	}
	if hw := width(hint...); hw > 0 && hw+width(segs...)+4 < m.w {
		m.line(c, m.w-1-hw, y, hw, hint...)
	}
}

func (m *Model) drawRow(c *draw.Canvas, cols []column, y int, r row, spark []float64, selected bool) {
	th := m.th
	x := 1
	for _, col := range cols {
		if col.cell == nil {
			// Same gradient as the CPU lane: calm cyan, warm only near a full core.
			draw.Spark(c, x, y, col.w, spark, th.Glyph, func(v float64) color.Color { return th.CPU(v * v) })
		} else {
			segs := col.cell(r)
			if col.right {
				x0 := x + col.w - min(col.w, width(segs...))
				m.line(c, x0, y, col.w-(x0-x), segs...)
			} else {
				m.line(c, x, y, col.w, segs...)
			}
		}
		x += col.w + 2
	}
	if r.exited {
		c.Map(draw.Rect{X: 0, Y: y, W: m.w, H: 1}, func(s draw.Style) draw.Style { return draw.Style{FG: th.Muted} })
		c.Text(cols[0].w+3, y, cols[1].w, r.name+" exited", m.st(th.Muted), th.Glyph.Ellipsis)
	}
	if !selected {
		return
	}
	// The selected row is styled as one segment, so inner colours never break the bar.
	c.Map(draw.Rect{X: 1, Y: y, W: m.w - 1, H: 1}, func(s draw.Style) draw.Style {
		if th.SelReverse {
			return draw.Style{Attr: draw.Reverse}
		}
		s.BG = th.Sel
		return s
	})
	c.Set(0, y, th.Glyph.Select, m.st(th.Accent))
}

// sparkLevel maps CPU% to a bar height on a square-root scale: absolute and ordered,
// but 12% still reads as a bar. Under 2% stays blank, as DESIGN.md asks.
func sparkLevel(cpu float64) float64 {
	if math.IsNaN(cpu) || cpu < 2 {
		return math.NaN()
	}
	return math.Sqrt(min(1, cpu/100))
}

// sparks returns each visible row's CPU over the history column's window, summed for groups.
func (m *Model) sparks(rows []row, l layout, now time.Time) map[string][]float64 {
	cells := 10
	if l.size == Wide {
		cells = 20
	}
	var keys []collector.Key
	for _, r := range rows {
		for _, p := range r.members {
			keys = append(keys, p.Key)
		}
	}
	series := m.eng.ProcCPUMany(keys, now.Add(-time.Duration(cells)*procEvery), now)
	out := make(map[string][]float64, len(rows))
	for _, r := range rows {
		sum := make([]float64, cells)
		for i := range sum {
			sum[i] = math.NaN()
		}
		for _, p := range r.members {
			pts := series[p.Key]
			for i, pt := range pts { // align on the newest point
				j := cells - len(pts) + i
				if j < 0 {
					continue
				}
				if v, ok := pt.Value.Get(); ok {
					sum[j] = nz(sum[j]) + v
				}
			}
		}
		for i, v := range sum {
			sum[i] = sparkLevel(v)
		}
		out[r.id] = sum
	}
	return out
}
