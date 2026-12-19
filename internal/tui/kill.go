package tui

import (
	"context"
	"fmt"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/knnedy/procstream/internal/collector"
	"github.com/knnedy/procstream/internal/engine"
	"github.com/knnedy/procstream/internal/procctl"
	"github.com/knnedy/procstream/internal/tui/draw"
)

// killState is an open kill confirmation: what will be signalled, what was skipped and why.
type killState struct {
	label   string // "chrome · 21877", "chrome · 15 processes", "4 tagged processes"
	tagged  bool
	targets []engine.ProcSample // alive now and allowed
	refused []engine.ProcSample // PID 1, kernel threads, ProcStream itself
	risky   map[string]int      // owner -> how many of the targets need a typed "yes"
	typed   string
}

func (k *killState) needsYes() bool { return len(k.risky) > 0 }

// killDoneMsg carries the outcome of a kill that ran in the background.
type killDoneMsg struct {
	label   string
	results []procctl.Result
}

// refuseKill says why a process is never killed from here, or "" when it may be.
func refuseKill(p engine.ProcSample) string {
	switch {
	case int(p.Key.PID) == os.Getpid():
		return "ProcStream itself"
	case p.Key.PID <= 1:
		return "PID 1"
	case runtime.GOOS == "linux" && (p.Key.PID == 2 || p.PPID == 2):
		return "kernel threads"
	}
	return ""
}

// openKill builds the confirmation for the tagged processes, or else the selected row.
func (m *Model) openKill() {
	if k := m.pickTargets(); k != nil {
		m.kill, m.dirty = k, true
	}
}

// pickTargets is what an action applies to: the tagged processes, else the selected row,
// split into allowed targets and refused ones, with the owners that need a typed "yes".
func (m *Model) pickTargets() *killState {
	alive := map[collector.Key]engine.ProcSample{}
	for _, p := range m.eng.LatestProcs().Procs {
		alive[p.Key] = p
	}
	k := &killState{risky: map[string]int{}}
	var picked []engine.ProcSample
	if len(m.tags) > 0 {
		k.tagged = true
		for key := range m.tags {
			if p, ok := alive[key]; ok {
				picked = append(picked, p)
			}
		}
		slices.SortFunc(picked, func(a, b engine.ProcSample) int { return int(a.Key.PID - b.Key.PID) })
		k.label = fmt.Sprintf("%d tagged processes", len(picked))
	} else if i := m.selIndex(); i >= 0 {
		r := m.tbl.rows[i]
		for _, p := range r.members {
			if p, ok := alive[p.Key]; ok { // in rewind, only what still runs now
				picked = append(picked, p)
			}
		}
		k.label = r.name + " " + m.th.Glyph.Dot + " " + strconv.Itoa(int(r.key.PID))
		if r.group {
			k.label = fmt.Sprintf("%s %s %d processes", r.name, m.th.Glyph.Dot, len(picked))
		}
	}
	if len(picked) == 0 {
		m.say("nothing to act on: it has already exited")
		return nil
	}
	for _, p := range picked {
		if refuseKill(p) != "" {
			k.refused = append(k.refused, p)
			continue
		}
		k.targets = append(k.targets, p)
		risk := procctl.Assess(procctl.Target{Key: p.Key, PPID: p.PPID, Name: p.Name, UID: p.UID, User: p.User})
		if risk.Dangerous() {
			owner := p.User
			if owner == "" {
				owner = "another user"
			}
			k.risky[owner]++
		}
	}
	return k
}

// killKey handles a key while the confirmation is open.
func (m *Model) killKey(key tea.KeyPressMsg) tea.Cmd {
	k := m.kill
	s := key.String()
	switch {
	case s == "esc" || (!k.needsYes() && s == "n"):
		m.kill = nil
	case len(k.targets) == 0:
	case !k.needsYes() && s == "y":
		return m.runKill()
	case k.needsYes() && s == "enter" && strings.EqualFold(k.typed, "yes"):
		return m.runKill()
	case k.needsYes() && s == "backspace":
		if r := []rune(k.typed); len(r) > 0 {
			k.typed = string(r[:len(r)-1])
		}
	case k.needsYes() && key.Text != "" && len([]rune(k.typed)) < 8:
		k.typed += key.Text
	}
	return nil
}

// runKill closes the confirmation and signals the targets in the background.
func (m *Model) runKill() tea.Cmd {
	k := m.kill
	m.kill, m.tags = nil, nil
	keys := make([]collector.Key, len(k.targets))
	for i, p := range k.targets {
		keys[i] = p.Key
	}
	m.say("killing " + k.label + "…")
	term, label := m.terminate, k.label
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		return killDoneMsg{label, term(ctx, keys, procctl.DefaultGrace)}
	}
}

// killReport says what happened in one line: "chrome: 14 exited, 1 killed".
func killReport(msg killDoneMsg) (string, bool) {
	var n [4]int
	var firstErr error
	for _, r := range msg.results {
		n[r.Outcome]++
		if r.Err != nil && firstErr == nil {
			firstErr = r.Err
		}
	}
	var parts []string
	for _, o := range []procctl.Outcome{procctl.Exited, procctl.Killed, procctl.Gone, procctl.Failed} {
		if n[o] > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", n[o], o))
		}
	}
	if len(msg.results) == 1 {
		parts = []string{msg.results[0].Outcome.String()}
	}
	s := msg.label + ": " + strings.Join(parts, ", ")
	if firstErr != nil {
		s += " (" + firstErr.Error() + ")"
	}
	return s, n[procctl.Failed] > 0
}

// toggleTag tags or untags the selected row's processes for a kill.
func (m *Model) toggleTag() {
	i := m.selIndex()
	if i < 0 {
		return
	}
	r := m.tbl.rows[i]
	if m.tags == nil {
		m.tags = map[collector.Key]bool{}
	}
	on := !m.tagged(r)
	for _, p := range r.members {
		if on {
			m.tags[p.Key] = true
		} else {
			delete(m.tags, p.Key)
		}
	}
	m.moveSel(1) // like a file manager: tag and move on
}

// tagged says every process of the row is tagged.
func (m *Model) tagged(r row) bool {
	if len(m.tags) == 0 || len(r.members) == 0 {
		return false
	}
	for _, p := range r.members {
		if !m.tags[p.Key] {
			return false
		}
	}
	return true
}

// targetLines describes what an action applies to: count, memory, owners, the command or
// the tagged list, the kill plan, what is skipped and whose processes need a typed "yes".
func (m *Model) targetLines(k *killState, verb string) [][]seg {
	th, g := m.th, m.th.Glyph
	dot := " " + g.Dot + " "
	var rss uint64
	users := map[string]bool{}
	for _, p := range k.targets {
		rss += p.RSS
		users[p.User] = true
	}
	owners := make([]string, 0, len(users))
	for u := range users {
		owners = append(owners, u)
	}
	slices.Sort(owners)

	var lines [][]seg
	add := func(s ...seg) { lines = append(lines, s) }
	n := len(k.targets)
	if n > 0 {
		add(seg{plural(n, "process", "processes"), m.bold(th.FG)}, seg{dot + draw.Bytes(float64(rss)), m.st(th.Mem)}, seg{dot + strings.Join(owners, ", "), m.st(th.Sub)})
		if n == 1 && !k.tagged {
			add(seg{k.targets[0].Cmd, m.st(th.Muted)})
		}
	}
	if k.tagged && n > 1 { // tagged: list them all, as many as fit
		add()
		room := max(1, m.h-14-len(lines))
		for i, p := range k.targets {
			if i == room-1 && n > room {
				add(seg{fmt.Sprintf("+%d more", n-i), m.st(th.Muted)})
				break
			}
			add(seg{fmt.Sprintf("%7d  ", p.Key.PID), m.st(th.Muted)}, seg{fmt.Sprintf("%-22s", p.Name), m.st(th.FG)}, seg{fmt.Sprintf("%-10s", p.User), m.st(th.Sub)}, seg{draw.Bytes(float64(p.RSS)), m.st(th.Mem)})
		}
	}
	add()
	if n > 0 && verb == "kill" {
		plan := "Sends SIGTERM, then SIGKILL after 3 s to any still running."
		if runtime.GOOS == "windows" {
			plan = "Ends them at once: Windows has no gentle way to ask."
		}
		add(seg{plan, m.st(th.Sub)})
		if svc := sharedService(k.targets); svc != "" { // killing it may just bring it back
			how := "systemctl stop " + svc
			if k.targets[0].UserService {
				how = "systemctl --user stop " + svc
			}
			add(seg{"Run by the " + svc + " service, which may restart it.", m.st(th.Muted)})
			add(seg{how, m.bold(th.Sub)}, seg{" keeps it down.", m.st(th.Muted)})
		}
	}
	if len(k.refused) > 0 {
		why := map[string]bool{}
		for _, p := range k.refused {
			why[refuseKill(p)] = true
		}
		reasons := make([]string, 0, len(why))
		for w := range why {
			reasons = append(reasons, w)
		}
		slices.Sort(reasons)
		lead := fmt.Sprintf("Skips %s: ", plural(len(k.refused), "process", "processes"))
		if n == 0 {
			lead = "Nothing to " + verb + ": "
		}
		add(seg{lead + strings.Join(reasons, ", ") + " are never touched from here.", m.st(th.Muted)})
	}
	if k.needsYes() {
		var who []string
		for _, o := range owners {
			if c := k.risky[o]; c > 0 {
				who = append(who, fmt.Sprintf("%s (%d)", o, c))
			}
		}
		if c := k.risky["another user"]; c > 0 {
			who = append(who, fmt.Sprintf("another user (%d)", c))
		}
		add(seg{g.Started + " Owned by " + strings.Join(who, ", ") + ": type yes to " + verb + ".", m.bold(th.Danger)})
	}

	return lines
}

// drawKill is the kill confirmation over the dimmed screen.
func (m *Model) drawKill(c *draw.Canvas) {
	th, g, k := m.th, m.th.Glyph, m.kill
	lines := m.targetLines(k, "kill")
	n := len(k.targets)
	w := min(m.w-4, 76)
	h := len(lines) + 5
	r := draw.Rect{X: (m.w - w) / 2, Y: max(1, (m.h-1-h)/2), W: w, H: h}
	draw.Dim(c, draw.Rect{X: 0, Y: 0, W: m.w, H: m.h - 1}, th)
	c.Clear(r)
	draw.Panel{Border: th.Danger, Fill: th.Raised, Title: dsegs(seg{"Kill", m.bold(th.Danger)}, m.sep(), seg{k.label, m.bold(th.FG)})}.Draw(c, r, g)
	ir := r.Inner()
	x, iw := ir.X+2, ir.W-4
	for i, l := range lines {
		m.line(c, x, ir.Y+1+i, iw, l...)
	}
	y := ir.Y + ir.H - 1
	switch {
	case n == 0:
		draw.Keycap(c, x, y, x+iw, "esc", "close", th)
	case k.needsYes():
		cur := ""
		if g.Unicode {
			cur = g.Select
		}
		xx := m.line(c, x, y, iw, seg{"type yes ", m.st(th.Muted)}, seg{k.typed, m.bold(th.Danger)}, seg{cur, m.st(th.Danger)}) + 3
		if strings.EqualFold(k.typed, "yes") {
			xx = m.dangerCap(c, xx, y, x+iw, m.enterKey(), "kill "+strconv.Itoa(n))
		}
		draw.Keycap(c, xx, y, x+iw, "esc", "cancel", th)
	default:
		xx := m.dangerCap(c, x, y, x+iw, "y", "kill "+strconv.Itoa(n))
		draw.Keycap(c, xx, y, x+iw, "n", "cancel", th)
	}
}

// dangerCap is a keycap whose key is red: the one key that destroys something.
func (m *Model) dangerCap(c *draw.Canvas, x, y, limit int, key, label string) int {
	end := draw.Keycap(c, x, y, limit, key, label, m.th)
	c.Map(draw.Rect{X: x, Y: y, W: len([]rune(key)) + 2, H: 1}, func(s draw.Style) draw.Style {
		s.FG = m.th.Danger
		return s
	})
	return end
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}

// sharedService is the systemd service every target runs in, or "" when they differ.
func sharedService(ps []engine.ProcSample) string {
	svc := ""
	for i, p := range ps {
		if p.Service == "" || (i > 0 && p.Service != svc) {
			return ""
		}
		svc = p.Service
	}
	return svc
}
