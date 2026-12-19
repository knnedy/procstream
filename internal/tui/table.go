package tui

import (
	"fmt"
	"image/color"
	"sort"
	"strconv"

	"github.com/knnedy/procstream/internal/engine"
	"github.com/knnedy/procstream/internal/tui/draw"
)

// column is one table column; right-aligned columns hold numbers.
type column struct {
	title string
	w     int
	right bool
	cell  func(p engine.ProcSample) seg
}

func (m *Model) columns(l layout, width int) []column {
	th := m.th
	pid := column{"PID", 7, true, func(p engine.ProcSample) seg { return seg{strconv.Itoa(int(p.Key.PID)), m.st(th.Muted)} }}
	name := column{"NAME", 18, false, func(p engine.ProcSample) seg { return seg{p.Name, m.st(th.FG)} }}
	usr := column{"USER", 10, false, func(p engine.ProcSample) seg {
		st := m.st(th.Sub)
		if p.UID == 0 || (p.User != "" && p.User != currentUser()) { // kill needs confirmation
			st = m.st(th.Time)
		}
		return seg{p.User, st}
	}}
	thr := column{"THR", 5, true, func(p engine.ProcSample) seg { return seg{strconv.Itoa(int(p.Threads)), m.st(th.Sub)} }}
	mem := column{"MEM", 8, true, func(p engine.ProcSample) seg { return seg{draw.Bytes(float64(p.RSS)), m.st(th.FG)} }}
	cpu := column{"CPU%", 7, true, func(p engine.ProcSample) seg {
		v, ok := p.CPU.Get()
		if !ok {
			return seg{"…", m.st(th.Muted)}
		}
		return seg{fmt.Sprintf("%.1f", v), m.st(m.cpuColor(v))}
	}}
	cmd := column{"COMMAND", 0, false, func(p engine.ProcSample) seg {
		c := p.Cmd
		if c == "" {
			c = "[" + p.Name + "]" // kernel threads and processes we may not read
		}
		return seg{c, m.st(th.Sub)}
	}}
	cols := []column{pid, name, mem, cpu}
	if l.size == Wide {
		cols = []column{pid, name, usr, thr, mem, cpu, cmd}
	}
	// NAME takes the slack in compact; COMMAND does in wide.
	fixed := len(cols) * 2
	for _, c := range cols {
		fixed += c.w
	}
	flex := 1
	if l.size == Wide {
		flex = len(cols) - 1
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

func (m *Model) drawTable(c *draw.Canvas, l layout, y, bottom int) {
	th := m.th
	snap := m.eng.LatestProcs()
	procs := append([]engine.ProcSample(nil), snap.Procs...)
	sort.SliceStable(procs, func(i, j int) bool {
		a, b := procs[i].CPU.Or(-1), procs[j].CPU.Or(-1)
		if a != b {
			return a > b
		}
		return procs[i].RSS > procs[j].RSS
	})
	if l.size == Wide {
		m.line(c, 1, y, m.w-2, seg{"Processes", m.bold(th.FG)}, m.sep(), seg{strconv.Itoa(len(procs)), m.st(th.Muted)})
		y++
	}
	cols := m.columns(l, m.w-2)
	x := 1
	for _, col := range cols {
		st := m.st(th.Muted)
		title := col.title
		if col.title == "CPU%" { // the sort column
			st, title = m.st(th.Accent), title+th.Glyph.SortDesc
		}
		if col.right {
			c.TextRight(x, y, col.w, title, st, "")
		} else {
			c.Text(x, y, col.w, title, st, "")
		}
		x += col.w + 2
	}
	y++
	for _, p := range procs {
		if y >= bottom {
			break
		}
		x := 1
		for _, col := range cols {
			s := col.cell(p)
			if col.right {
				c.TextRight(x, y, col.w, s.text, s.st, th.Glyph.Ellipsis)
			} else {
				c.Text(x, y, col.w, s.text, s.st, th.Glyph.Ellipsis)
			}
			x += col.w + 2
		}
		y++
	}
}
