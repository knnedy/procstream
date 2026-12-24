package tui

import (
	tea "charm.land/bubbletea/v2"
	"github.com/knnedy/procstream/internal/tui/draw"
)

// helpGroup is one titled list of keys on the help screen.
type helpGroup struct {
	title string
	keys  [][2]string
	now   bool // the mode the user is in: its title is lit
}

// helpState is the open help screen; off scrolls it when it does not fit.
type helpState struct {
	off, lines int
}

// helpGroups lists every key, the current mode's group first lit.
func (m *Model) helpGroups() []helpGroup {
	enter := m.enterKey()
	gs := []helpGroup{
		{title: "Move", keys: [][2]string{
			{"j k", "down / up"}, {"g G", "top / bottom"}, {"ctrl+d u", "half a page"},
			{"l h", "open / close group"}, {enter, "open group or details"}, {"1-4", "chart cpu/mem/net/disk"},
		}},
		{title: "View", keys: [][2]string{
			{"/", "filter"}, {"s S", "sort column / reverse"}, {"a", "group by app or not"},
			{"t", "tree"}, {"w", "select what's wrong"}, {"f", "follow, pinned on top"},
		}},
		{title: "Act", now: len(m.tags) > 0, keys: [][2]string{
			{"space", "tag"}, {"x", "kill"}, {"K", "send a signal"}, {"r", "renice"},
			{"y", "copy PID or command"}, {"o", "ports and open files"},
		}},
		{title: "Rewind", now: m.mo.rewind, keys: [][2]string{
			{"[ ]", "one sample back / on"}, {"{ }", "one minute back / on"}, {"n N", "next / previous spike"},
			{"p", "freeze now"}, {"m '", "mark / jump to a mark"}, {"c", "compare with now"},
			{"i", "list slowdowns"},
			{"esc", "back to live"},
		}},
		{title: "Filter", now: m.tbl.v.filter != "", keys: [][2]string{
			{"cpu>50", "percent of one core"}, {"mem>1G", "also K M G, <"}, {"user:root", "pid:1,2 threads>100"},
			{"state:zombie", "name: cmd:"}, {"svc:nginx", "container:any"}, {"!term", "negate a term"},
		}},
	}
	if !m.opts.NoMouse {
		gs = append(gs, helpGroup{title: "Mouse", keys: [][2]string{
			{"click", "select, open a chart"}, {"wheel", "scroll the list"}, {"drag", "scrub the history"},
		}})
	}
	return append(gs, helpGroup{title: "Anywhere", keys: [][2]string{{"esc", "close, clear, back"}, {":", "commands: port, go, pid"}, {"?", "this help"}, {"q", "quit"}}})
}

// helpKey handles a key while help is open: it scrolls or closes.
func (m *Model) helpKey(k tea.KeyPressMsg) tea.Cmd {
	h := m.help
	switch k.String() {
	case "q":
		return tea.Quit
	case "esc", "?":
		m.help = nil
	case "j", "down":
		h.off++
	case "k", "up":
		h.off--
	case "g", "home":
		h.off = 0
	case "G", "end", "space", "ctrl+d", "pgdown":
		h.off += 10
	case "ctrl+u", "pgup":
		h.off -= 10
	}
	h.off = max(0, min(h.off, h.lines))
	return nil
}

const helpKeyW = 14 // the key column: a space, state:zombie, a space

const helpDescW = 22 // the longest description

// drawHelp packs the groups into as many columns as fit, scrolling the rest.
func (m *Model) drawHelp(c *draw.Canvas) {
	th, g := m.th, m.th.Glyph
	groups := m.helpGroups()
	colW := helpKeyW + helpDescW + 1
	cols := max(1, min(3, (m.w-4)/colW))

	// Each group is a title, its keys and a blank line; fill column by column in order.
	total := 0
	for _, gr := range groups {
		total += len(gr.keys) + 2
	}
	per := (total + cols - 1) / cols
	type cell struct {
		col, y int
		segs   []seg
		key    string
	}
	var cells []cell
	col, y := 0, 0
	for _, gr := range groups {
		if n := len(gr.keys) + 1; y > 0 && y+n > per && col < cols-1 {
			col, y = col+1, 0
		}
		ts := m.bold(th.Muted)
		title := gr.title
		if gr.now {
			ts, title = m.bold(th.Accent), title+"  "+g.Live+" now"
		}
		cells = append(cells, cell{col, y, []seg{{title, ts}}, ""})
		y++
		for _, k := range gr.keys {
			cells = append(cells, cell{col, y, []seg{{k[1], m.st(th.Sub)}}, k[0]})
			y++
		}
		y++
	}
	height := 0
	for _, ce := range cells {
		height = max(height, ce.y+1)
	}
	w := cols*colW + 4
	r := draw.Rect{X: (m.w - w) / 2, Y: 1, W: w, H: min(m.h-2, height+3)}
	r.Y = max(1, (m.h-1-r.H)/2)
	draw.Dim(c, draw.Rect{X: 0, Y: 0, W: m.w, H: m.h - 1}, th)
	c.Clear(r)
	draw.Panel{Border: th.Accent, Fill: th.Raised, Title: dsegs(seg{"Keys", m.bold(th.Accent)}, m.sep(), seg{"esc or ? closes", m.st(th.Muted)})}.Draw(c, r, g)
	ir := r.Inner()
	rows := ir.H - 1
	h := m.help
	h.lines = max(0, height-rows)
	h.off = min(h.off, h.lines)
	cw := colW
	for _, ce := range cells {
		yy := ce.y - h.off
		if yy < 0 || yy >= rows {
			continue
		}
		x := ir.X + 2 + ce.col*cw
		if ce.key == "" {
			m.line(c, x, ir.Y+yy, cw-2, ce.segs...)
			continue
		}
		m.line(c, x+1, ir.Y+yy, helpKeyW-1, seg{ce.key, m.bold(th.FG)})
		m.line(c, x+helpKeyW, ir.Y+yy, cw-helpKeyW-1, ce.segs...)
	}
	if h.lines > 0 {
		m.line(c, ir.X+2, ir.Y+ir.H-1, ir.W-4, seg{"j k scroll for more", m.st(th.Muted)})
	}
}
