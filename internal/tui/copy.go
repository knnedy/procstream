package tui

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/knnedy/procstream/internal/tui/draw"
)

// copyItem is one thing y can copy.
type copyItem struct {
	key, name, text string
}

// copyState is the open copy overlay: the choices with their text, previewed.
type copyState struct {
	label string
	items []copyItem
	cur   int
}

// copyDoneMsg reports how the text reached a clipboard.
type copyDoneMsg struct {
	what string
	tool string // the system tool that took it, or "" when only the terminal got it
	err  error  // why the tool could not be used
}

// openCopy previews the PID, command and summary of the selected row.
func (m *Model) openCopy() {
	i := m.selIndex()
	if i < 0 {
		return
	}
	r := m.tbl.rows[i]
	pids := make([]string, 0, len(r.members))
	for _, p := range r.members {
		pids = append(pids, strconv.Itoa(int(p.Key.PID)))
	}
	if len(pids) == 0 {
		pids = []string{strconv.Itoa(int(r.key.PID))}
	}
	cmd := r.cmd
	if r.group && len(r.members) > 0 {
		cmd = r.members[0].Cmd
	}
	name := r.name
	if r.group {
		name += " (" + plural(r.count, "process", "processes") + ")"
	}
	at := m.mo.at
	if at.IsZero() {
		at = time.Now()
	}
	sum := name
	if f := coresFact(r.cpu); f != "" {
		sum += ", " + f
	}
	sum += ", " + draw.Bytes(float64(r.rss)) + " at " + clock(at)
	pidName := "PID"
	if len(pids) > 1 {
		pidName = "PIDs"
	}
	items := []copyItem{{"p", pidName, strings.Join(pids, " ")}, {"s", "summary", sum}}
	if cmd != "" {
		items = append(items[:1], append([]copyItem{{"c", "command", cmd}}, items[1:]...)...)
	}
	m.copy, m.dirty = &copyState{label: r.name, items: items}, true
}

// copyKey handles a key while the copy overlay is open.
func (m *Model) copyKey(k tea.KeyPressMsg) tea.Cmd {
	c := m.copy
	switch s := k.String(); s {
	case "esc", "q":
		m.copy = nil
	case "j", "down":
		c.cur = min(len(c.items)-1, c.cur+1)
	case "k", "up":
		c.cur = max(0, c.cur-1)
	case "enter", "y":
		return m.doCopy(c.items[c.cur])
	default:
		for _, it := range c.items {
			if it.key == s {
				return m.doCopy(it)
			}
		}
	}
	return nil
}

// doCopy sends the text to the terminal's clipboard (OSC 52, which works over SSH) and,
// on a local session, to the system clipboard tool too, since some terminals ignore OSC 52.
func (m *Model) doCopy(it copyItem) tea.Cmd {
	m.copy = nil
	what, text, clip := it.name, it.text, m.clip
	if what == "PID" || what == "PIDs" {
		what += " " + text
	}
	return tea.Batch(tea.SetClipboard(text), func() tea.Msg {
		tool, err := clip(text)
		return copyDoneMsg{what, tool, err}
	})
}

// errRemote means the session is over SSH, so a local tool would fill the wrong clipboard.
var errRemote = errors.New("over SSH")

// systemClip pipes text to this machine's clipboard tool, if there is one.
func systemClip(text string) (string, error) {
	if os.Getenv("SSH_CONNECTION") != "" || os.Getenv("SSH_TTY") != "" {
		return "", errRemote
	}
	err := exec.ErrNotFound
	for _, t := range clipTools() {
		if _, e := exec.LookPath(t[0]); e != nil {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		cmd := exec.CommandContext(ctx, t[0], t[1:]...)
		cmd.Stdin = strings.NewReader(text)
		err = cmd.Run()
		cancel()
		if err == nil {
			return t[0], nil
		}
	}
	return "", err
}

// ClipboardTool names the system clipboard tool copy would use, without running it;
// "" means copy goes through the terminal only.
func ClipboardTool() string {
	for _, t := range clipTools() {
		if _, err := exec.LookPath(t[0]); err == nil {
			return t[0]
		}
	}
	return ""
}

// clipTools are this session's clipboard tools, best first, with their arguments.
func clipTools() [][]string {
	var tools [][]string
	switch runtime.GOOS {
	case "darwin":
		tools = [][]string{{"pbcopy"}}
	case "windows":
		tools = [][]string{{"clip"}}
	default:
		if os.Getenv("WAYLAND_DISPLAY") != "" {
			tools = append(tools, []string{"wl-copy"})
		}
		if os.Getenv("DISPLAY") != "" {
			tools = append(tools, []string{"xclip", "-selection", "clipboard"}, []string{"xsel", "--clipboard", "--input"})
		}
	}
	return tools
}

// copyReport is the note after a copy: plain when a tool took it, honest when only the
// terminal was asked.
func copyReport(msg copyDoneMsg) string {
	switch {
	case msg.tool != "":
		return "copied " + msg.what
	case errors.Is(msg.err, errRemote):
		return "copied " + msg.what + " through the terminal"
	}
	hint := "install wl-clipboard or xclip"
	switch {
	case runtime.GOOS == "darwin" || runtime.GOOS == "windows":
		hint = "your terminal may not allow it"
	case os.Getenv("WAYLAND_DISPLAY") != "":
		hint = "install wl-clipboard"
	case os.Getenv("DISPLAY") != "":
		hint = "install xclip"
	}
	return "copied " + msg.what + " through the terminal; if it does not paste, " + hint
}

// drawCopy is the copy overlay: each choice with its key and the exact text it copies.
func (m *Model) drawCopy(c *draw.Canvas) {
	th, g, cs := m.th, m.th.Glyph, m.copy
	w := min(m.w-4, 76)
	h := len(cs.items) + 5
	r := draw.Rect{X: (m.w - w) / 2, Y: max(1, (m.h-1-h)/2), W: w, H: h}
	draw.Dim(c, draw.Rect{X: 0, Y: 0, W: m.w, H: m.h - 1}, th)
	c.Clear(r)
	draw.Panel{Border: th.Accent, Fill: th.Raised, Title: dsegs(seg{"Copy", m.bold(th.Accent)}, m.sep(), seg{cs.label, m.bold(th.FG)})}.Draw(c, r, g)
	ir := r.Inner()
	x, iw := ir.X+2, ir.W-4
	for i, it := range cs.items {
		y := ir.Y + 1 + i
		xx := draw.Keycap(c, x+2, y, x+iw, it.key, "", th)
		m.line(c, xx, y, 10, seg{it.name, m.st(th.Sub)})
		m.line(c, xx+10, y, x+iw-xx-10, seg{it.text, m.st(th.FG)})
		if i == cs.cur {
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
	y := ir.Y + ir.H - 1
	xx := draw.Keycap(c, x, y, x+iw, m.enterKey(), "copy", th)
	draw.Keycap(c, xx, y, x+iw, "esc", "cancel", th)
}
