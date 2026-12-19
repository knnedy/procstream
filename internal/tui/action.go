package tui

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/knnedy/procstream/internal/collector"
	"github.com/knnedy/procstream/internal/procctl"
	"github.com/knnedy/procstream/internal/tui/draw"
)

// What an action overlay does.
const (
	actSignal = iota
	actRenice
)

// choice is one line of an action's list.
type choice struct {
	name, desc string
	value      int
}

// actionState is an open signal or renice overlay: pick from a list, then (for risky
// targets) type yes.
type actionState struct {
	kind    int
	t       *killState
	choices []choice
	cur     int
	now     int  // the choice the targets have now (renice), or -1
	typing  bool // risky targets: waiting for "yes"
}

// actionDoneMsg reports a signal or renice that ran in the background.
type actionDoneMsg struct {
	text string
	bad  bool
}

type procKey = collector.Key

// procActions are the OS calls actions make; tests replace them.
type procActions struct {
	send        func(k procKey, name string) error
	setPriority func(k procKey, v int) error
	priorityOf  func(k procKey) (int, error)
	signals     func() []procctl.SigInfo
	priorities  func() []procctl.Priority
}

func defaultActions() procActions {
	return procActions{procctl.Send, procctl.SetPriority, procctl.PriorityOf, procctl.Signals, procctl.Priorities}
}

// openAction opens the signal (K) or renice (r) overlay for the tagged or selected processes.
func (m *Model) openAction(kind int) {
	t := m.pickTargets()
	if t == nil {
		return
	}
	a := &actionState{kind: kind, t: t, now: -1}
	if kind == actSignal {
		for _, s := range m.acts.signals() {
			a.choices = append(a.choices, choice{name: s.Name, desc: s.Desc})
		}
	} else {
		for i, p := range m.acts.priorities() {
			label := p.Label
			if !m.th.Glyph.Unicode {
				label = strings.ReplaceAll(label, "−", "-")
			}
			name, desc, _ := strings.Cut(label, "  ")
			a.choices = append(a.choices, choice{name: name, desc: desc, value: p.Value})
			if p.Value == 0 && !strings.Contains(p.Label, "idle") || p.Label == "normal" {
				a.cur = i // start on normal
			}
		}
		if len(t.targets) > 0 {
			if v, err := m.acts.priorityOf(t.targets[0].Key); err == nil {
				for i, c := range a.choices {
					if c.value == v {
						a.now, a.cur = i, i
					}
				}
			}
		}
	}
	m.action, m.dirty = a, true
}

// actionKey handles a key while an action overlay is open.
func (m *Model) actionKey(key tea.KeyPressMsg) tea.Cmd {
	a := m.action
	s := key.String()
	if s == "esc" {
		m.action = nil
		return nil
	}
	if len(a.t.targets) == 0 {
		return nil
	}
	if a.typing {
		switch {
		case s == "enter" && strings.EqualFold(a.t.typed, "yes"):
			return m.runAction()
		case s == "backspace":
			if r := []rune(a.t.typed); len(r) > 0 {
				a.t.typed = string(r[:len(r)-1])
			}
		case key.Text != "" && len([]rune(a.t.typed)) < 8:
			a.t.typed += key.Text
		}
		return nil
	}
	switch s {
	case "j", "down":
		a.cur = min(len(a.choices)-1, a.cur+1)
	case "k", "up":
		a.cur = max(0, a.cur-1)
	case "g", "home":
		a.cur = 0
	case "G", "end":
		a.cur = len(a.choices) - 1
	case "enter":
		if a.t.needsYes() {
			a.typing = true
			return nil
		}
		return m.runAction()
	}
	return nil
}

// runAction closes the overlay and applies the choice to every target in the background.
func (m *Model) runAction() tea.Cmd {
	a := m.action
	m.action, m.tags = nil, nil
	ch, label, kind, acts := a.choices[a.cur], a.t.label, a.kind, m.acts
	keys := make([]procKey, len(a.t.targets))
	for i, p := range a.t.targets {
		keys[i] = p.Key
	}
	return func() tea.Msg {
		var failed int
		var first error
		for _, k := range keys {
			var err error
			if kind == actSignal {
				err = acts.send(k, ch.name)
			} else {
				err = acts.setPriority(k, ch.value)
			}
			if err != nil {
				failed++
				if first == nil {
					first = err
				}
			}
		}
		text := "sent " + ch.name + " to " + label
		if kind == actRenice {
			text = "renice " + label + " to " + ch.name
		}
		switch {
		case failed == len(keys) && len(keys) == 1:
			return actionDoneMsg{text + ": " + plainErr(first), true}
		case failed > 0:
			return actionDoneMsg{fmt.Sprintf("%s: %d of %d failed (%s)", text, failed, len(keys), plainErr(first)), true}
		}
		return actionDoneMsg{text, false}
	}
}

// plainErr is an error as a short phrase.
func plainErr(err error) string {
	switch {
	case errors.Is(err, procctl.ErrUnsupported):
		return "not supported here"
	case err == nil:
		return ""
	}
	return err.Error()
}

// drawAction is the signal or renice overlay over the dimmed screen.
func (m *Model) drawAction(c *draw.Canvas) {
	th, g, a := m.th, m.th.Glyph, m.action
	verb, title, border := "signal", "Signal", th.Danger
	if a.kind == actRenice {
		verb, title, border = "renice", "Renice", th.Accent
	}
	lines := m.targetLines(a.t, verb)
	n := len(a.t.targets)
	listH := 0
	if n > 0 {
		listH = len(a.choices) + 1
	}
	w := min(m.w-4, 76)
	h := min(m.h-2, len(lines)+listH+5)
	r := draw.Rect{X: (m.w - w) / 2, Y: max(1, (m.h-1-h)/2), W: w, H: h}
	draw.Dim(c, draw.Rect{X: 0, Y: 0, W: m.w, H: m.h - 1}, th)
	c.Clear(r)
	draw.Panel{Border: border, Fill: th.Raised, Title: dsegs(seg{title, m.bold(border)}, m.sep(), seg{a.t.label, m.bold(th.FG)})}.Draw(c, r, g)
	ir := r.Inner()
	x, iw := ir.X+2, ir.W-4
	y := ir.Y + 1
	bottom := ir.Y + ir.H - 1

	// The list first, so the choice sits where the eye lands; the facts follow.
	if n > 0 {
		rows := min(len(a.choices), bottom-y-len(lines)-1)
		off := max(0, min(a.cur-rows/2, len(a.choices)-rows))
		for i := off; i < off+rows; i++ {
			ch := a.choices[i]
			st, ds := m.st(th.FG), m.st(th.Muted)
			if i == a.cur {
				st = m.bold(th.FG)
			}
			m.line(c, x+2, y, 8, seg{ch.name, st})
			xx := m.line(c, x+10, y, iw-10, seg{ch.desc, ds})
			if i == a.now {
				m.line(c, max(xx+2, x+26), y, 12, seg{g.Live + " now", m.st(th.Sub)})
			}
			if i == a.cur {
				c.Map(draw.Rect{X: x, Y: y, W: iw, H: 1}, func(s draw.Style) draw.Style {
					if th.SelReverse {
						return draw.Style{Attr: draw.Reverse}
					}
					s.BG = th.Sel
					return s
				})
				c.Set(x, y, g.Select, draw.Style{FG: border, BG: c.At(x, y).BG})
			}
			y++
		}
		y++
	}
	for _, l := range lines {
		if y >= bottom {
			break
		}
		m.line(c, x, y, iw, l...)
		y++
	}

	ch := choice{}
	if n > 0 {
		ch = a.choices[a.cur]
	}
	act := "send " + ch.name
	if a.kind == actRenice {
		act = "set " + ch.name
	}
	switch {
	case n == 0:
		draw.Keycap(c, x, bottom, x+iw, "esc", "close", th)
	case a.typing:
		cur := ""
		if g.Unicode {
			cur = g.Select
		}
		xx := m.line(c, x, bottom, iw, seg{"type yes ", m.st(th.Muted)}, seg{a.t.typed, m.bold(th.Danger)}, seg{cur, m.st(th.Danger)}) + 3
		if strings.EqualFold(a.t.typed, "yes") {
			xx = m.dangerCap(c, xx, bottom, x+iw, m.enterKey(), act)
		}
		draw.Keycap(c, xx, bottom, x+iw, "esc", "cancel", th)
	default:
		xx := draw.Keycap(c, x, bottom, x+iw, "j k", "choose", th)
		if a.t.needsYes() {
			xx = draw.Keycap(c, xx, bottom, x+iw, m.enterKey(), act+" (then type yes)", th)
		} else if a.kind == actSignal {
			xx = m.dangerCap(c, xx, bottom, x+iw, m.enterKey(), act+" to "+strconv.Itoa(n))
		} else {
			xx = draw.Keycap(c, xx, bottom, x+iw, m.enterKey(), act, th)
		}
		draw.Keycap(c, xx, bottom, x+iw, "esc", "cancel", th)
	}
}
