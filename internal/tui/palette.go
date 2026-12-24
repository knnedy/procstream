package tui

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/knnedy/procstream/internal/tui/draw"
)

// command is one palette entry. A command with a key replays that key, so the palette and
// the keys can never disagree; one with an arg runs its own code on what follows its name.
type command struct {
	name, desc, key string
	arg             string // placeholder for the argument, e.g. "<port>"
	run             func(m *Model, arg string) tea.Cmd
}

// paletteState is the open palette: what is typed and which match is chosen.
type paletteState struct {
	text string
	cur  int
}

// portOwnersMsg answers "port 3000": who holds it.
type portOwnersMsg struct {
	port   uint32
	pids   []int32
	hidden bool
	err    error
}

func commands() []command {
	sortBy := func(s sortCol) func(*Model, string) tea.Cmd {
		return func(m *Model, _ string) tea.Cmd {
			m.tbl.v.sort, m.tbl.v.desc, m.tbl.viewMoved = s, s.descByDefault(), true
			return nil
		}
	}
	chart := func(i int) func(*Model, string) tea.Cmd {
		return func(m *Model, _ string) tea.Cmd { m.chart = i; return nil }
	}
	return []command{
		{name: "port", arg: "<port>", desc: "who listens on a port", run: (*Model).portCommand},
		{name: "pid", arg: "<pid>", desc: "show processes by PID", run: (*Model).pidCommand},
		{name: "go", arg: "<14:20 or -5m>", desc: "rewind to a time", run: (*Model).goCommand},
		{name: "filter", arg: "<terms>", desc: "filter the list", run: func(m *Model, a string) tea.Cmd {
			m.tbl.v.filter, m.tbl.viewMoved = a, true
			return nil
		}},
		{name: "kill", key: "x", desc: "kill the selected or tagged"},
		{name: "signal", key: "K", desc: "send a signal"},
		{name: "renice", key: "r", desc: "change priority"},
		{name: "follow", key: "f", desc: "follow, pinned on top"},
		{name: "copy", key: "y", desc: "copy PID, command or summary"},
		{name: "open files", key: "o", desc: "ports and open files"},
		{name: "tag", key: "space", desc: "tag the selected"},
		{name: "what's wrong", key: "w", desc: "select the culprit"},
		{name: "sort cpu", desc: "sort by CPU", run: sortBy(byCPU)},
		{name: "sort mem", desc: "sort by memory", run: sortBy(byMem)},
		{name: "sort growth", desc: "steadiest memory growth first", run: sortBy(byGrowth)},
		{name: "sort pid", desc: "sort by PID", run: sortBy(byPID)},
		{name: "sort name", desc: "sort by name", run: sortBy(byName)},
		{name: "sort user", desc: "sort by user", run: sortBy(byUser)},
		{name: "sort threads", desc: "sort by threads", run: sortBy(byThreads)},
		{name: "sort disk", desc: "sort by " + ioLabel() + " read plus write", run: sortBy(byDisk)},
		{name: "group by app", desc: "one row per app", run: func(m *Model, _ string) tea.Cmd {
			m.tbl.v.group, m.tbl.v.tree, m.tbl.viewMoved = true, false, true
			return nil
		}},
		{name: "every process", desc: "one row per process", run: func(m *Model, _ string) tea.Cmd {
			m.tbl.v.group, m.tbl.v.tree, m.tbl.viewMoved = false, false, true
			return nil
		}},
		{name: "tree", key: "t", desc: "parents and children"},
		{name: "freeze", key: "p", desc: "stop the list moving"},
		{name: "live", desc: "back to live", run: func(m *Model, _ string) tea.Cmd { m.goLive(); return nil }},
		{name: "spike", key: "n", desc: "jump to the next spike"},
		{name: "slowdowns", key: "i", desc: "what slowed this machine, and when"},
		{name: "compare", key: "c", desc: "compare the cursor with now"},
		{name: "chart cpu", key: "1", desc: "big chart: CPU", run: chart(0)},
		{name: "chart memory", key: "2", desc: "big chart: memory", run: chart(1)},
		{name: "chart network", key: "3", desc: "big chart: network", run: chart(2)},
		{name: "chart disk", key: "4", desc: "big chart: disk", run: chart(3)},
		{name: "help", key: "?", desc: "every key"},
		{name: "quit", key: "q", desc: "leave ProcStream"},
	}
}

// match is a command the typed text selects, with the argument typed after its name.
type match struct {
	cmd   command
	arg   string
	score int
}

// paletteMatches ranks commands: name prefix first, then word prefix, then letters in order.
func paletteMatches(text string) []match {
	q := strings.ToLower(strings.TrimLeft(text, " "))
	var out []match
	for i, c := range commands() {
		score, arg := -1, ""
		switch {
		case c.arg != "" && strings.HasPrefix(q, c.name+" "):
			score, arg = 0, strings.TrimSpace(q[len(c.name):])
		case q == "":
			score = 3
		case strings.HasPrefix(c.name, q):
			score = 0
		case strings.Contains(" "+c.name, " "+q), subsequence(initials(c.name), q):
			score = 1
		case subsequence(c.name, q):
			score = 2
		}
		if score >= 0 {
			out = append(out, match{c, arg, score*100 + i})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].score < out[j].score })
	return out
}

// initials is the first letter of each word: "sort growth" is "sg".
func initials(s string) string {
	var b strings.Builder
	for _, w := range strings.Fields(s) {
		b.WriteByte(w[0])
	}
	return b.String()
}

func subsequence(s, q string) bool {
	i := 0
	for _, r := range s {
		if i < len(q) && byte(r) == q[i] {
			i++
		}
	}
	return i == len(q)
}

// paletteKey handles a key while the palette is open.
func (m *Model) paletteKey(k tea.KeyPressMsg) tea.Cmd {
	p := m.palette
	ms := paletteMatches(p.text)
	switch k.String() {
	case "esc":
		m.palette = nil
	case "down", "ctrl+n", "ctrl+j":
		p.cur++
	case "up", "ctrl+p", "ctrl+k":
		p.cur--
	case "tab":
		if p.cur < len(ms) {
			p.text = ms[p.cur].cmd.name
			if ms[p.cur].cmd.arg != "" {
				p.text += " "
			}
		}
	case "backspace":
		if p.text == "" {
			m.palette = nil
		} else {
			r := []rune(p.text)
			p.text = string(r[:len(r)-1])
		}
		p.cur = 0
	case "ctrl+u":
		p.text, p.cur = "", 0
	case "enter":
		if p.cur >= len(ms) {
			return nil
		}
		m.palette = nil
		return m.runCommand(ms[p.cur])
	default:
		if k.Text != "" && k.Mod&^tea.ModShift == 0 {
			p.text, p.cur = p.text+k.Text, 0
		}
	}
	if m.palette != nil {
		p.cur = max(0, min(p.cur, len(paletteMatches(p.text))-1))
	}
	return nil
}

func (m *Model) runCommand(mt match) tea.Cmd {
	c := mt.cmd
	if c.arg != "" && mt.arg == "" {
		m.palette = &paletteState{text: c.name + " "} // ask for the argument
		return nil
	}
	if c.run != nil {
		return c.run(m, mt.arg)
	}
	msg := tea.KeyPressMsg{Code: []rune(c.key)[0], Text: c.key}
	if c.key == "space" {
		msg = tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
	}
	return m.onKey(msg)
}

// portCommand finds who holds a port in the background, then filters to them.
func (m *Model) portCommand(arg string) tea.Cmd {
	n, err := strconv.ParseUint(strings.TrimPrefix(arg, ":"), 10, 16)
	if err != nil || n == 0 {
		m.sayBad("not a port: " + arg)
		return nil
	}
	m.say(fmt.Sprintf("looking for port %d%s", n, m.th.Glyph.Ellipsis))
	owners := m.portOwners
	return func() tea.Msg {
		pids, hidden, err := owners(context.Background(), uint32(n))
		return portOwnersMsg{uint32(n), pids, hidden, err}
	}
}

// portReport shows the owners, or says plainly why there are none.
func (m *Model) portReport(msg portOwnersMsg) {
	switch {
	case msg.err != nil:
		m.sayBad(fmt.Sprintf("port %d: %s", msg.port, plainInspErr(msg.err)))
	case len(msg.pids) == 0 && msg.hidden:
		m.sayBad(fmt.Sprintf("port %d is held by another user's process; run ProcStream with sudo to see which", msg.port))
	case len(msg.pids) == 0:
		m.say(fmt.Sprintf("nothing listens on port %d", msg.port))
	default:
		m.showPIDs(msg.pids)
		names := map[int32]string{}
		for _, p := range m.eng.LatestProcs().Procs {
			names[p.Key.PID] = p.Name
		}
		var who []string
		for _, pid := range msg.pids {
			who = append(who, fmt.Sprintf("%s %d", or2(names[pid], "pid"), pid))
		}
		s := fmt.Sprintf("port %d: %s", msg.port, strings.Join(who, ", "))
		if msg.hidden {
			s += ", and another user's process"
		}
		m.say(s + "; esc clears")
	}
}

func or2(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

// showPIDs filters the list to these processes, one row each, so none hides in a group.
func (m *Model) showPIDs(pids []int32) {
	ss := make([]string, len(pids))
	for i, p := range pids {
		ss[i] = strconv.Itoa(int(p))
	}
	t := &m.tbl
	t.v.filter, t.v.group, t.v.tree, t.viewMoved = "pid:"+strings.Join(ss, ","), false, false, true
	t.sel, t.picked = "", false // the first match gets selected
	if m.startedWith != nil {
		m.startedWith["list"] = "all" // looking up a PID is not a choice of view to remember
	}
}

func (m *Model) pidCommand(arg string) tea.Cmd {
	var pids []int32
	for _, f := range strings.FieldsFunc(arg, func(r rune) bool { return r == ',' || r == ' ' }) {
		n, err := strconv.ParseInt(f, 10, 32)
		if err != nil || n <= 0 {
			m.sayBad("not a PID: " + f)
			return nil
		}
		pids = append(pids, int32(n))
	}
	if len(pids) > 0 {
		m.showPIDs(pids)
	}
	return nil
}

// goCommand rewinds to a clock time (14:20, 14:20:05) or an age (-5m, 90s, 2m30s).
func (m *Model) goCommand(arg string) tea.Cmd {
	at, err := m.parseWhen(arg)
	if err != nil {
		m.sayBad(err.Error())
		return nil
	}
	latest := m.eng.LatestSystem().At
	if !at.Before(latest) {
		m.goLive()
		return nil
	}
	all := m.eng.SystemHistory(latest.Add(-m.historySpan()), latest)
	if len(all) == 0 {
		return nil
	}
	if at.Before(all[0].At) {
		m.say("history starts at " + clock(all[0].At) + "; showing that")
	}
	m.rewindTo(at)
	return nil
}

func (m *Model) parseWhen(s string) (time.Time, error) {
	latest := m.eng.LatestSystem().At
	s = strings.TrimSpace(s)
	if d, err := time.ParseDuration(strings.TrimPrefix(s, "-")); err == nil {
		return latest.Add(-d), nil
	}
	for _, layout := range []string{"15:04:05", "15:04"} {
		if t, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			l := latest.In(time.Local)
			at := time.Date(l.Year(), l.Month(), l.Day(), t.Hour(), t.Minute(), t.Second(), 0, time.Local)
			if at.After(latest) {
				at = at.AddDate(0, 0, -1) // 23:50 typed just after midnight means yesterday
			}
			return at, nil
		}
	}
	return time.Time{}, errors.New("not a time: " + s + " (try 14:20 or -5m)")
}

// drawPalette is the palette: the typed line, then the matches with their keys.
func (m *Model) drawPalette(c *draw.Canvas) {
	th, g, p := m.th, m.th.Glyph, m.palette
	ms := paletteMatches(p.text)
	w := min(m.w-4, 72)
	shown := max(1, min(len(ms), 10, m.h-8))
	r := draw.Rect{X: (m.w - w) / 2, Y: max(1, m.h/6), W: w, H: shown + 4}
	draw.Dim(c, draw.Rect{X: 0, Y: 0, W: m.w, H: m.h - 1}, th)
	c.Clear(r)
	draw.Panel{Border: th.Accent, Fill: th.Raised, Title: dsegs(seg{"Commands", m.bold(th.Accent)})}.Draw(c, r, g)
	ir := r.Inner()
	x, iw := ir.X+1, ir.W-2
	m.line(c, x, ir.Y, iw, seg{": ", m.bold(th.Accent)}, seg{p.text, m.bold(th.FG)}, seg{" ", draw.Style{Attr: draw.Reverse}})
	c.Fill(draw.Rect{X: ir.X, Y: ir.Y + 1, W: ir.W, H: 1}, g.H, m.st(th.Faint))
	if len(ms) == 0 {
		m.line(c, x+1, ir.Y+2, iw-1, seg{"no command matches " + strconv.Quote(p.text), m.st(th.Muted)})
		return
	}
	off := max(0, p.cur-shown+1)
	for i := 0; i < shown && off+i < len(ms); i++ {
		mt, y := ms[off+i], ir.Y+2+i
		name := mt.cmd.name
		if mt.cmd.arg != "" {
			name += " " + or2(mt.arg, mt.cmd.arg)
		}
		desc := mt.cmd.desc
		if mt.arg != "" {
			desc = m.argPreview(mt)
		}
		key := mt.cmd.key
		kw := len([]rune(key))
		nameW := min(24, iw-kw-4)
		m.line(c, x+1, y, nameW, seg{name, m.bold(th.FG)})
		m.line(c, x+1+nameW+1, y, iw-nameW-kw-4, seg{desc, m.st(th.Sub)})
		if key != "" {
			m.line(c, x+iw-kw, y, kw, seg{key, m.st(th.Accent)})
		}
		if off+i == p.cur {
			c.Map(draw.Rect{X: x, Y: y, W: iw, H: 1}, func(s draw.Style) draw.Style {
				if th.SelReverse {
					return draw.Style{Attr: draw.Reverse}
				}
				s.BG = th.Sel
				return s
			})
			c.Set(x, y, g.Select, draw.Style{FG: th.Accent, BG: c.At(x, y).BG})
		}
	}
}

// argPreview says what enter will do with the typed argument.
func (m *Model) argPreview(mt match) string {
	switch mt.cmd.name {
	case "port":
		return "show who listens on " + mt.arg
	case "pid":
		return "show only " + mt.arg
	case "go":
		if at, err := m.parseWhen(mt.arg); err == nil {
			return "rewind to " + clock(at)
		}
		return "try 14:20 or -5m"
	}
	return mt.cmd.desc
}

func or2Glyph(unicode bool, u, ascii string) string {
	if unicode {
		return u
	}
	return ascii
}
