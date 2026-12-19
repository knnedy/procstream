package tui

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/knnedy/procstream/internal/collector"
	"github.com/knnedy/procstream/internal/tui/draw"
)

// inspectMax caps how many processes of a group are read for the o overlay.
const inspectMax = 32

// portsEvery is how often the details panel re-reads the selected process's ports.
const portsEvery = 5 * time.Second

// inspState is the open "what it has open" overlay.
type inspState struct {
	label   string
	group   bool
	loading bool
	pids    []int32
	results []collector.Inspection
	skipped int // members beyond inspectMax
	off     int // scroll
	lines   int // lines last drawn, for scrolling
}

type inspectDoneMsg struct {
	label   string
	pids    []int32
	results []collector.Inspection
}

// portsMsg carries the selected process's listening ports for the details panel.
type portsMsg struct {
	key   collector.Key
	ports []uint32
}

// portCache is the details panel's last port reading.
type portCache struct {
	key   collector.Key
	at    time.Time
	ports []uint32
}

// openInspect reads the selected row's open sockets and files in the background.
func (m *Model) openInspect() tea.Cmd {
	i := m.selIndex()
	if i < 0 {
		return nil
	}
	r := m.tbl.rows[i]
	alive := map[collector.Key]bool{}
	for _, p := range m.eng.LatestProcs().Procs {
		alive[p.Key] = true
	}
	var keys []collector.Key
	for _, p := range r.members {
		if alive[p.Key] {
			keys = append(keys, p.Key)
		}
	}
	if len(keys) == 0 {
		m.say("nothing to inspect: it has already exited")
		return nil
	}
	st := &inspState{label: r.name + " " + m.th.Glyph.Dot + " " + strconv.Itoa(int(r.key.PID)), group: r.group, loading: true}
	if r.group {
		st.label = fmt.Sprintf("%s %s %d processes", r.name, m.th.Glyph.Dot, len(keys))
	}
	if len(keys) > inspectMax {
		st.skipped, keys = len(keys)-inspectMax, keys[:inspectMax]
	}
	m.insp, m.dirty = st, true
	inspect, label := m.inspect, st.label
	return func() tea.Msg {
		out := inspectDoneMsg{label: label}
		for _, k := range keys {
			out.pids = append(out.pids, k.PID)
			out.results = append(out.results, inspect(context.Background(), k))
		}
		return out
	}
}

// portsCmd re-reads the selected process's listening ports when the reading is stale.
// macOS needs lsof for this, too heavy to run every few seconds: there only o reads it.
func (m *Model) portsCmd() tea.Cmd {
	if runtime.GOOS == "darwin" || m.size() != Wide {
		return nil
	}
	i := m.selIndex()
	if i < 0 || m.tbl.rows[i].group || m.tbl.rows[i].exited {
		return nil
	}
	k := m.tbl.rows[i].key
	if m.ports.key == k && time.Since(m.ports.at) < portsEvery {
		return nil
	}
	m.ports = portCache{key: k, at: time.Now(), ports: m.ports.portsIf(k)}
	inspect := m.inspect
	return func() tea.Msg {
		in := inspect(context.Background(), k)
		var ports []uint32
		for _, s := range in.Sockets {
			if s.Listening() && !slices.Contains(ports, s.Port) {
				ports = append(ports, s.Port)
			}
		}
		slices.Sort(ports)
		return portsMsg{k, ports}
	}
}

// portsIf keeps the old reading while the same process is re-read, so the line does not blink.
func (p portCache) portsIf(k collector.Key) []uint32 {
	if p.key == k {
		return p.ports
	}
	return nil
}

// inspKey handles a key while the overlay is open.
func (m *Model) inspKey(k tea.KeyPressMsg) {
	st := m.insp
	page := max(1, m.h-10)
	switch k.String() {
	case "esc", "q", "o":
		m.insp = nil
	case "j", "down":
		st.off++
	case "k", "up":
		st.off--
	case "ctrl+d", "pgdown", "space":
		st.off += page / 2
	case "ctrl+u", "pgup":
		st.off -= page / 2
	case "g", "home":
		st.off = 0
	case "G", "end":
		st.off = st.lines
	}
	st.off = max(0, min(st.off, st.lines-page))
}

// inspLines lays out the overlay's content: listening, connections, files, each with
// a header and the reason when the OS would not say.
func (m *Model) inspLines(st *inspState, w int) [][]seg {
	th, g := m.th, m.th.Glyph
	var listen, conns, files [][]seg
	var sockErr, fileErr error
	pipes, other := 0, 0
	pidCol := func(pid int32) seg {
		if !st.group {
			return seg{}
		}
		return seg{fmt.Sprintf("%7d  ", pid), m.st(th.Muted)}
	}
	arrow := " → "
	if !g.Unicode {
		arrow = " -> "
	}
	for i, in := range st.results {
		pid := st.pids[i]
		if in.SocketsErr != nil && sockErr == nil {
			sockErr = in.SocketsErr
		}
		if in.FilesErr != nil && fileErr == nil {
			fileErr = in.FilesErr
		}
		for _, s := range in.Sockets {
			if s.Listening() {
				listen = append(listen, []seg{pidCol(pid), {fmt.Sprintf("%-5s ", s.Proto), m.st(th.Muted)}, {s.Local, m.bold(th.Net)}})
				continue
			}
			conns = append(conns, []seg{pidCol(pid), {fmt.Sprintf("%-5s ", s.Proto), m.st(th.Muted)}, {s.Local, m.st(th.Sub)}, {arrow, m.st(th.Faint)}, {s.Remote, m.st(th.FG)}, {"  " + strings.ToLower(s.State), m.st(th.Muted)}})
		}
		for _, f := range in.Files {
			fd := "    "
			if f.FD >= 0 {
				fd = fmt.Sprintf("%4d", f.FD)
			}
			files = append(files, []seg{pidCol(pid), {fd + "  ", m.st(th.Muted)}, {f.Path, m.st(th.FG)}})
		}
		pipes += max(0, in.Pipes)
		other += max(0, in.Other)
	}
	var out [][]seg
	section := func(title string, n int, rows [][]seg, err error, extra string) {
		h := []seg{{title, m.bold(th.Muted)}}
		if n > 0 {
			h = append(h, seg{" " + g.Dot + " " + strconv.Itoa(n), m.st(th.Muted)})
		}
		if extra != "" {
			h = append(h, seg{"   " + extra, m.st(th.Faint)})
		}
		out = append(out, h)
		switch {
		case len(rows) > 0:
			for _, r := range rows {
				out = append(out, append([]seg{{"  ", draw.Style{}}}, r...))
			}
			if err != nil { // a group where some members could not be read
				out = append(out, []seg{{"  some: " + plainInspErr(err), m.st(th.Muted)}})
			}
		case err != nil:
			out = append(out, []seg{{"  " + plainInspErr(err), m.st(th.Muted)}})
		default:
			out = append(out, []seg{{"  none", m.st(th.Faint)}})
		}
		out = append(out, nil)
	}
	section("LISTENING", len(listen), listen, sockErr, "")
	section("CONNECTIONS", len(conns), conns, sockErr, "")
	var extra []string
	if pipes > 0 {
		extra = append(extra, plural(pipes, "pipe", "pipes"))
	}
	if other > 0 {
		extra = append(extra, fmt.Sprintf("%d other (unix sockets, events)", other))
	}
	section("FILES", len(files), files, fileErr, strings.Join(extra, " "+g.Dot+" "))
	if st.skipped > 0 {
		out = append(out, []seg{{fmt.Sprintf("Read the first %d processes; %d more not shown.", inspectMax, st.skipped), m.st(th.Muted)}})
	}
	return out
}

func plainInspErr(err error) string {
	switch {
	case errors.Is(err, collector.ErrNeedsRoot):
		return "hidden: another user's process (run ProcStream with sudo to see it)"
	case errors.Is(err, collector.ErrExited):
		return "it exited while being read"
	}
	return err.Error()
}

// drawInspect is the overlay: what the process has open, scrollable.
func (m *Model) drawInspect(c *draw.Canvas) {
	th, g, st := m.th, m.th.Glyph, m.insp
	w := min(m.w-4, 100)
	h := m.h - 3
	r := draw.Rect{X: (m.w - w) / 2, Y: 1, W: w, H: h}
	draw.Dim(c, draw.Rect{X: 0, Y: 0, W: m.w, H: m.h - 1}, th)
	c.Clear(r)
	draw.Panel{Border: th.Accent, Fill: th.Raised, Title: dsegs(seg{"Open", m.bold(th.Accent)}, m.sep(), seg{st.label, m.bold(th.FG)})}.Draw(c, r, g)
	ir := r.Inner()
	x, iw := ir.X+2, ir.W-4
	bottom := ir.Y + ir.H - 1
	if st.loading {
		m.line(c, x, ir.Y+1, iw, seg{"reading" + g.Ellipsis, m.st(th.Muted)})
		draw.Keycap(c, x, bottom, x+iw, "esc", "close", th)
		return
	}
	lines := m.inspLines(st, iw)
	st.lines = len(lines)
	rows := bottom - 1 - (ir.Y + 1)
	st.off = max(0, min(st.off, len(lines)-rows))
	for i := 0; i < rows && st.off+i < len(lines); i++ {
		m.line(c, x, ir.Y+1+i, iw, lines[st.off+i]...)
	}
	xx := x
	if len(lines) > rows {
		xx = draw.Keycap(c, x, bottom, x+iw, "j k", "scroll", th)
		pos := fmt.Sprintf("%d-%d of %d", st.off+1, min(len(lines), st.off+rows), len(lines))
		c.TextRight(x, bottom, iw, pos, m.st(th.Muted), "")
	}
	draw.Keycap(c, xx, bottom, x+iw, "esc", "close", th)
}
