package tui

import (
	"fmt"
	"image/color"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/knnedy/procstream/internal/collector"
	"github.com/knnedy/procstream/internal/engine"
	"github.com/knnedy/procstream/internal/tui/draw"
)

// exitedFor is how long a selected process that exited stays visible, muted.
const exitedFor = 2 * time.Second

// m.procEvery() is the process sampling interval: one history cell per scan.
func (m *Model) procEvery() time.Duration { _, p := m.eng.Intervals(); return p }

// tableState is the process table's state across frames.
type tableState struct {
	v         view
	sel       string // selected row id; follows the process, never the row index
	off       int    // first visible row
	filtering bool   // typing into the filter
	rows      []row  // rows as last drawn, for keys and mouse
	viewMoved bool   // the user changed the view, so a missing row was not an exit
	picked    bool   // the user chose a row; until then the selection stays on the top row

	ghost      *row // the selected process that just exited
	ghostAt    int
	ghostUntil time.Time

	bodyY, bodyH int // where rows were drawn, for the mouse

	follow string           // the followed row's id: pinned on top, selected, kept after it exits
	shown  map[sortCol]bool // sorts whose column is on screen, for s to cycle through
	built  struct {         // the last buildRows, reused while neither the snapshot nor the view moved
		procs *engine.ProcSample
		n     int
		rows  []row
	}
	sparkCache struct {
		at    time.Time
		cells int
		ids   string
		out   map[string][]float64
	}
	followLast *row // its last copy, shown once it has exited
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
	name := column{"NAME", 22, false, func(r row) []seg {
		s := []seg{{r.prefix, m.st(th.Faint)}, {r.name, m.st(th.FG)}}
		if r.group {
			s[1].st = m.bold(th.FG)
			s = append(s, seg{"  " + strconv.Itoa(r.count), m.st(th.Muted)})
		}
		if m.gone(r) { // rewinding: this has exited since the cursor's moment
			s[1].st = m.st(th.Muted)
			s = append(s, seg{" gone now", m.st(th.Time)})
		}
		return s
	}}
	usr := column{"USER", 8, false, func(r row) []seg {
		st := m.st(th.Sub)
		if r.risky { // kill needs a typed confirmation
			st = m.st(th.Time)
		}
		return []seg{{r.user, st}}
	}}
	thr := column{"THR", 4, true, func(r row) []seg { return []seg{{strconv.Itoa(int(r.threads)), m.st(th.Sub)}} }}
	mem := column{"MEM", 9, true, func(r row) []seg { return []seg{{draw.Bytes(float64(r.rss)), m.st(th.FG)}} }}
	cpu := column{"CPU%", 7, true, func(r row) []seg {
		if math.IsNaN(r.cpu) {
			return []seg{{"…", m.st(th.Muted)}}
		}
		return []seg{{fmt.Sprintf("%.1f", r.cpu), m.st(m.cpuColor(r.cpu))}}
	}}
	disk := column{ioTitle(), 8, true, func(r row) []seg {
		switch {
		case math.IsNaN(r.disk):
			return []seg{{"-", m.st(th.Faint)}} // not readable: said in details, never a fake 0
		case r.disk < 1024:
			return []seg{{"0", m.st(th.Faint)}}
		}
		return []seg{{draw.Bytes(r.disk), m.st(th.Disk)}}
	}}
	histW := 10
	if l.size == Wide {
		histW = 20
	}
	hist := column{"", histW, false, nil} // drawn as a sparkline; its title says how far back
	cmd := column{"COMMAND", 0, false, func(r row) []seg {
		c := r.cmd
		if c == "" {
			c = "[" + r.name + "]" // kernel threads, and processes we may not read
		}
		s := []seg{{c, m.st(th.Sub)}}
		if g := m.tbl.v.growthOf(r); g > 0 { // leak watch leads the command, where it is read first
			s = append([]seg{{m.growthBadge(g) + "  ", m.bold(th.Time)}}, s...)
		}
		return s
	}}
	if l.size != Wide { // no command column: the badge follows the name
		base := name.cell
		name.cell = func(r row) []seg {
			s := base(r)
			if m.tbl.v.growthOf(r) > 0 {
				s = append(s, seg{" " + m.growthArrow(), m.bold(th.Time)})
			}
			return s
		}
	}
	hasDisk := false // a column of dashes is noise: show it once anything can be read
	for _, r := range m.tbl.rows {
		hasDisk = hasDisk || !math.IsNaN(r.disk)
	}
	short := hist
	short.w = 12
	// Layouts best first; the first that fits wins. COMMAND needs 12 columns to be worth it.
	type layoutCols struct {
		cols []column
		cmd  bool
	}
	var tries []layoutCols
	if l.size == Wide {
		if hasDisk {
			tries = append(tries,
				layoutCols{[]column{pid, name, usr, thr, mem, cpu, disk, hist, cmd}, true},
				layoutCols{[]column{pid, name, usr, thr, mem, cpu, disk, short, cmd}, true},
				layoutCols{[]column{pid, name, usr, mem, cpu, disk, short, cmd}, true})
		}
		tries = append(tries, layoutCols{[]column{pid, name, usr, thr, mem, cpu, hist, cmd}, true})
		if hasDisk {
			tries = append(tries, layoutCols{[]column{pid, name, usr, mem, cpu, disk, hist}, false})
		}
		tries = append(tries, layoutCols{[]column{pid, name, usr, thr, mem, cpu, hist}, false})
	}
	tries = append(tries, layoutCols{[]column{pid, name, usr, mem, cpu, hist}, false})
	var cols []column
	need := func() int {
		n := 0
		for i, c := range cols {
			n += c.w + colGap(cols, i)
		}
		return n
	}
	flex := 1 // NAME takes the slack without COMMAND; COMMAND does with it
	for _, t := range tries {
		cols = t.cols
		room := 0
		if t.cmd {
			room = 12
		}
		if need()+room <= width {
			if t.cmd {
				flex = len(cols) - 1
			}
			break
		}
	}
	if need() > width {
		cols[len(cols)-1].w = 10
	}
	if over := need() - width; over > 0 {
		cols[1].w = max(10, cols[1].w-over)
	}
	cols[flex].w = max(cols[flex].w, width-need()+cols[flex].w)
	return cols
}

// growthBadge is leak watch's mark: "↗ +420 MiB/10m".
func (m *Model) growthBadge(g float64) string {
	return m.growthArrow() + " +" + draw.Bytes(g) + "/10m"
}

func (m *Model) growthArrow() string {
	if m.th.Glyph.Unicode {
		return "↗"
	}
	return "^"
}

// colGap is the space after column i: one, or two before the history and the command.
func colGap(cols []column, i int) int {
	if i+1 < len(cols) && (cols[i+1].cell == nil || cols[i+1].title == "COMMAND") {
		return 2
	}
	return 1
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
	if len(procs) > 0 {
		at := m.mo.procs.At
		if at.IsZero() {
			at = m.eng.LatestProcs().At
		}
		t.v.growth = m.eng.Growth(at)
	}
	if t.follow != "" && t.sel != "" && t.sel != t.follow && t.rows != nil {
		m.stopFollow("stopped following") // the user moved the selection away
	}
	rows := m.pinFollowed(procs, m.builtRows(procs), now)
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
	if (idx < 0 || !t.picked) && len(rows) > 0 && t.ghost == nil {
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
	n, flt := 0, parseFilter(f)
	for _, p := range procs {
		if flt.match(p) {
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
	t.sel, t.picked = t.rows[i].id, true
	m.dirty = true
}

// drawTable draws the process panel over r: title and hints in the border, then the
// column header and the rows that fit.
func (m *Model) drawTable(c *draw.Canvas, r draw.Rect, l layout) {
	th, t := m.th, &m.tbl
	snap := m.mo.procs
	rows := t.rows // built by drawDeck first, so the details panel sees the same rows
	if r.H < 3 {
		return
	}
	title, hint := m.tableTitle(l, matching(snap.Procs, t.v.filter), len(snap.Procs))
	draw.Panel{Border: th.Border, Fill: th.Panel, Title: dsegs(title...), Right: dsegs(hint...)}.Draw(c, r, th.Glyph)
	ir := r.Inner()
	y := ir.Y

	t.bodyY, t.bodyH = y+1, max(0, ir.H-1)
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
	cols := m.columns(l, ir.W-2)
	t.shown = map[sortCol]bool{byPID: true, byName: true, byUser: true, byGrowth: true}
	for _, c := range cols {
		for s := sortCol(0); s < numSortCols; s++ {
			if c.title == s.title() {
				t.shown[s] = true
			}
		}
	}
	x := ir.X + 1
	for i, col := range cols {
		title, st := col.title, m.st(th.Muted)
		if col.cell == nil {
			title = "LAST 2 MIN"
		}
		if title == "MEM" && t.v.sort == byGrowth {
			title = byGrowth.title()
		}
		if title != "" && title == t.v.sort.title() {
			arrow := th.Glyph.SortAsc
			if t.v.desc {
				arrow = th.Glyph.SortDesc
			}
			title, st = title+arrow, m.bold(th.Accent)
		}
		if col.right {
			c.TextRight(x, y, col.w, title, st, "")
		} else {
			c.Text(x, y, col.w, title, st, "")
		}
		x += col.w + colGap(cols, i)
	}
	y++
	for i, row := range visible {
		m.drawRow(c, cols, ir.X, y+i, ir.W, row, spark[row.id], t.off+i == sel)
	}
	if len(rows) == 0 && t.v.filter != "" {
		m.line(c, ir.X+1, y, ir.W-2, seg{"no process matches \"" + t.v.filter + "\"", m.st(th.Muted)}, seg{"  esc", m.st(th.Accent)}, seg{" clears it", m.st(th.Muted)})
	}
}

// tableTitle is the panel title (name, count, view, filter) and the hint at its right.
func (m *Model) tableTitle(l layout, shown, total int) ([]seg, []seg) {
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
	if t.follow != "" && len(t.rows) > 0 && t.rows[0].id == t.follow {
		segs = append(segs, m.sep(), seg{"following " + t.rows[0].name, m.bold(m.pick())})
	}
	if n := len(m.tags); n > 0 {
		segs = append(segs, m.sep(), seg{strconv.Itoa(n) + " tagged", m.bold(th.Danger)})
	}
	if m.mo.rewind { // "Processes at 14:03:12 · 298"
		segs = append([]seg{{"Processes", m.bold(th.FG)}, {" at " + clock(m.mo.at), m.st(th.Time)}}, segs[1:]...)
	}
	if t.filtering || t.v.filter != "" {
		cursor := ""
		if t.filtering {
			cursor = th.Glyph.Select
		}
		segs = append(segs, m.sep(), seg{"/ ", m.st(th.Accent)}, seg{t.v.filter, m.st(th.FG)}, seg{cursor, m.st(th.Accent)})

		if t.filtering && t.v.filter == "" { // the syntax, where it is typed
			segs = append(segs, seg{"  try  cpu>50  mem>1G  user:root  !name:code", m.st(th.Muted)})
		}
		if bad := parseFilter(t.v.filter).bad; len(bad) > 0 && !(t.filtering && strings.HasSuffix(t.v.filter, bad[len(bad)-1])) {
			segs = append(segs, m.sep(), seg{"not understood: " + strings.Join(bad, " "), m.bold(th.Danger)})
		}
	}
	var hint []seg
	switch {
	case t.filtering:
		hint = append(m.key("enter", "keep"), append([]seg{m.sep()}, m.key("esc", "clear")...)...)
	case l.size == Wide:
		hint = m.key("/", "filter")
	}
	return segs, hint
}

// drawRow draws one row across w cells from x0: the selection bar sits at x0.
func (m *Model) drawRow(c *draw.Canvas, cols []column, x0, y, w int, r row, spark []float64, selected bool) {
	th := m.th
	x := x0 + 1
	rowCol := th.CPU(min(1, nz(r.cpu)/100))
	for i, col := range cols {
		if col.cell == nil {
			// One steady colour per row (its current load), so busy rows don't flicker.
			draw.Spark(c, x, y, col.w, spark, th.Glyph, func(float64) color.Color { return rowCol })
		} else {
			segs := col.cell(r)
			if col.right {
				xr := x + col.w - min(col.w, width(segs...))
				m.line(c, xr, y, col.w-(xr-x), segs...)
			} else {
				m.line(c, x, y, col.w, segs...)
			}
		}
		x += col.w + colGap(cols, i)
	}
	if r.exited {
		c.Map(draw.Rect{X: x0, Y: y, W: w, H: 1}, func(s draw.Style) draw.Style { return draw.Style{FG: th.Muted, BG: s.BG} })
		label := r.name + " exited"
		if !r.exitedAt.IsZero() {
			label += " " + clock(r.exitedAt)
		}
		c.Text(x0+1+cols[0].w+colGap(cols, 0), y, cols[1].w, label, m.st(th.Muted), th.Glyph.Ellipsis)
	}
	if !selected {
		if m.tagged(r) { // tagged for a kill: a red dot where the selection bar goes
			c.Set(x0, y, th.Glyph.Live, m.bold(th.Danger))
		}
		return
	}
	// The selected row is styled as one segment, so inner colours never break the bar.
	c.Map(draw.Rect{X: x0, Y: y, W: w, H: 1}, func(s draw.Style) draw.Style {
		if th.SelReverse {
			return draw.Style{Attr: draw.Reverse}
		}
		s.BG = th.Sel
		return s
	})
	c.Set(x0, y, th.Glyph.Select, draw.Style{FG: m.pick(), BG: c.At(x0, y).BG})
	if m.tagged(r) {
		c.Set(x0, y, th.Glyph.Select, draw.Style{FG: th.Danger, BG: c.At(x0, y).BG})
	}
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
	var ids strings.Builder  // the same rows at the same moment draw the same sparklines:
	for _, r := range rows { // animation frames between samples reuse them
		ids.WriteString(r.id)
		ids.WriteByte(' ')
	}
	sc := &m.tbl.sparkCache
	if sc.out != nil && sc.at.Equal(now) && sc.cells == cells && sc.ids == ids.String() {
		return sc.out
	}
	defer func() { sc.at, sc.cells, sc.ids = now, cells, ids.String() }()
	var keys []collector.Key
	for _, r := range rows {
		for _, p := range r.members {
			keys = append(keys, p.Key)
		}
	}
	series := m.eng.ProcCPUMany(keys, now.Add(-procSpan), now)
	out := make(map[string][]float64, len(rows))
	for _, r := range rows {
		sum := m.memberSeries(r, cells, now, func(p engine.ProcSample) []engine.Point { return series[p.Key] })
		for i, v := range sum {
			sum[i] = sparkLevel(v)
		}
		out[r.id] = sum
	}
	sc.out = out
	return out
}

// builtRows groups and sorts procs, reusing the last result for the same snapshot and view:
// frames between samples (motion, the 1 s system tick) then skip the work.
func (m *Model) builtRows(procs []engine.ProcSample) []row {
	t := &m.tbl
	var first *engine.ProcSample
	if len(procs) > 0 {
		first = &procs[0]
	}
	b := &t.built
	if t.viewMoved || b.rows == nil || b.procs != first || b.n != len(procs) {
		b.procs, b.n, b.rows = first, len(procs), buildRows(procs, t.v)
	}
	return slices.Clone(b.rows) // callers splice into it
}
