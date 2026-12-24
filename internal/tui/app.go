// Package tui is the ProcStream terminal UI: a Bubble Tea program over the engine.
package tui

import (
	"context"
	"fmt"
	"image/color"
	"os"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/knnedy/procstream/internal/collector"
	"github.com/knnedy/procstream/internal/engine"
	"github.com/knnedy/procstream/internal/procctl"
	"github.com/knnedy/procstream/internal/theme"
	"github.com/knnedy/procstream/internal/tui/draw"
)

// Options are the user's display choices.
type Options struct {
	Theme    string // auto, dark or light
	Color    string // auto, truecolor, 256, 16 or none
	NoMouse  bool
	NoMotion bool

	// How the list starts.
	Filter string  // filter syntax, as typed after /
	Sort   string  // cpu, mem, pid, name, user, threads, disk or growth
	Tree   bool    // tree view instead of grouping by app
	PIDs   []int32 // show only these, one row each

	View   map[string]string       // remembered sort, order, list and chart; the options above win
	OnQuit func(map[string]string) // gets the view choices changed since the start, if any
	Note   string                  // a warning to show first

	Demo Demo // procstream --demo: the made-up laptop answers instead of this machine
}

// Demo stands in for the machine in procstream --demo, so no action reaches a real process.
type Demo interface {
	User() string
	UID() int32                // the demo user's, so risk is judged as the demo's user, not this machine's
	Kill(keys []collector.Key) // the demo processes exit
	Inspect(ctx context.Context, k collector.Key) collector.Inspection
	PortOwners(ctx context.Context, port uint32) ([]int32, bool, error)
}

var sortNames = map[string]sortCol{"cpu": byCPU, "mem": byMem, "memory": byMem, "pid": byPID, "name": byName,
	"user": byUser, "threads": byThreads, "disk": byDisk, "growth": byGrowth}

// Check reports the first option that cannot work, in words for the command line.
func (o Options) Check() error {
	if _, ok := sortNames[strings.ToLower(o.Sort)]; o.Sort != "" && !ok {
		return fmt.Errorf("--sort %q: use cpu, mem, pid, name, user, threads, disk or growth", o.Sort)
	}
	if bad := parseFilter(o.Filter).bad; len(bad) > 0 {
		return fmt.Errorf("--filter: %q is not understood (try cpu>50 mem>1G user:root !name:code)", bad[0])
	}
	switch strings.ToLower(o.Theme) {
	case "", "auto", "dark", "light":
	default:
		return fmt.Errorf("--theme %q: use auto, dark or light", o.Theme)
	}
	return nil
}

// startView applies the options that shape the list.
func (m *Model) startView() {
	o, t := m.opts, &m.tbl
	m.useView(o.View)
	if s, ok := sortNames[strings.ToLower(o.Sort)]; ok {
		t.v.sort, t.v.desc = s, s.descByDefault()
	}
	t.v.filter, t.v.tree = o.Filter, t.v.tree || o.Tree
	if len(o.PIDs) > 0 {
		m.showPIDs(o.PIDs)
	}
	m.startedWith = m.viewNow()
	if o.Note != "" {
		m.sayBad(o.Note)
	}
}

// Size is the layout class from DESIGN.md.
type Size int

const (
	TooSmall Size = iota // under 80x24
	Compact              // 80-119 columns or under 30 rows
	Wide                 // 120+ columns and 30+ rows (a maximized laptop terminal)
)

func classify(w, h int) Size {
	switch {
	case w < 80 || h < 24:
		return TooSmall
	case w >= 120 && h >= 30:
		return Wide
	}
	return Compact
}

// updateMsg says the engine has new samples.
type updateMsg engine.Update

// Model is the whole UI state.
type Model struct {
	eng     *engine.Engine
	static  collector.Static
	updates <-chan engine.Update
	opts    Options

	th        theme.Theme
	autoTheme bool
	autoColor bool

	w, h   int
	canvas *draw.Canvas
	view   string
	dirty  bool

	eases     map[string]*easer // displayed values on their way to the latest sample
	frameAt   time.Time         // the moment this frame is drawn for
	animating bool              // the last frame had a value still moving
	framing   bool              // a frame tick is pending

	tbl         tableState
	startedWith map[string]string // the view at the start, to tell what the user changed

	termBg         color.Color // the background the terminal reported, nil until it does
	diag           diagState   // the what's wrong line
	diagMemo       diagMemo
	frameOnly      bool        // this render is a motion frame and nothing else changed
	redraw         movingParts // where the eased parts were drawn, for motion frames
	detailsOpen    bool        // 80x24: the details panel as an overlay (enter opens, esc closes)
	chart          int         // the big chart: chartCPU, chartMem, chartNet or chartDisk
	tileY0, tileY1 int         // rows the tiles were drawn on, for the mouse

	rw        rewindState // the cursor into history; off is live
	mo        moment      // what the current frame shows, resolved once per frame
	strips    []timeStrip // where a click or drag picks a moment
	dragging  bool        // the left button went down on a time strip
	drag      timeStrip   // which one, so the drag may leave it
	marks     map[rune]time.Time
	pending   string     // "m" or "'" waiting for its letter
	note      note       // a short message in the key bar
	comparing bool       // the compare overlay is open
	slow      *slowState // the open slowdown list
	slowSeen  slowSeen

	tags       map[collector.Key]bool // processes tagged with space for one kill
	kill       *killState             // the open kill confirmation
	terminate  func(context.Context, []collector.Key, time.Duration) []procctl.Result
	action     *actionState // the open signal or renice overlay
	copy       *copyState   // the open copy overlay
	insp       *inspState   // the open "what it has open" overlay
	help       *helpState   // the open help screen
	palette    *paletteState
	portOwners func(context.Context, uint32) ([]int32, bool, error)
	assess     func(procctl.Target) procctl.Risk // whose a process is, for the typed "yes"
	inspect    func(context.Context, collector.Key) collector.Inspection
	ports      portCache // the selected process's listening ports, for details
	clip       func(string) (string, error)
	acts       procActions
}

// New builds the model; th is the starting theme until the terminal reports its background.
func New(eng *engine.Engine, static collector.Static, updates <-chan engine.Update, th theme.Theme, opts Options) *Model {
	m := &Model{
		eng: eng, static: static, updates: updates, opts: opts, th: th,
		autoTheme: opts.Theme == "" || opts.Theme == "auto",
		autoColor: opts.Color == "" || opts.Color == "auto",
		canvas:    draw.New(0, 0), dirty: true, eases: map[string]*easer{}, tbl: newTableState(), terminate: procctl.Terminate, acts: defaultActions(), clip: systemClip, inspect: collector.Inspect, portOwners: collector.PortOwners, assess: procctl.Assess,
	}
	if d := opts.Demo; d != nil {
		m.useDemo(d)
	}
	m.startView()
	return m
}

// useDemo points every action at the demo: kill, signal and renice pretend, open files and
// ports are made up, and the user is the demo's.
func (m *Model) useDemo(d Demo) {
	userName = d.User()
	m.terminate = func(_ context.Context, keys []collector.Key, _ time.Duration) []procctl.Result {
		d.Kill(keys)
		out := make([]procctl.Result, len(keys))
		for i, k := range keys {
			out[i] = procctl.Result{Key: k, Outcome: procctl.Exited}
		}
		return out
	}
	nice := map[collector.Key]int{}
	m.acts.send = func(collector.Key, string) error { return nil }
	m.acts.priorityOf = func(k collector.Key) (int, error) { return nice[k], nil }
	m.acts.setPriority = func(k collector.Key, v int) error { nice[k] = v; return nil }
	m.inspect, m.portOwners = d.Inspect, d.PortOwners
	m.assess = func(t procctl.Target) procctl.Risk {
		r := procctl.Assess(t)
		r.OtherUser = t.UID != d.UID()
		return r
	}
}

func (m *Model) waitUpdate() tea.Cmd {
	return func() tea.Msg {
		u, ok := <-m.updates
		if !ok {
			return nil
		}
		return updateMsg(u)
	}
}

func (m *Model) Init() tea.Cmd {
	cmds := []tea.Cmd{m.waitUpdate()}
	if m.autoTheme {
		cmds = append(cmds, tea.RequestBackgroundColor)
	}
	return tea.Batch(cmds...)
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if _, ok := msg.(frameMsg); ok {
		m.frameOnly = !m.dirty || m.frameOnly // nothing else changed: only the eased parts move
	} else {
		m.frameOnly = false
	}
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h, m.dirty = msg.Width, msg.Height, true
	case updateMsg:
		m.dirty = true
		return m, tea.Batch(m.waitUpdate(), m.portsCmd(), m.frameCmd())
	case frameMsg:
		return m, m.onFrame()
	case inspectDoneMsg:
		if m.insp != nil && m.insp.label == msg.label {
			m.insp.pids, m.insp.results, m.insp.loading, m.dirty = msg.pids, msg.results, false, true
		}
	case portsMsg:
		if m.ports.key == msg.key {
			m.ports.ports, m.dirty = msg.ports, true
		}
	case portOwnersMsg:
		m.portReport(msg)
	case copyDoneMsg:
		m.say(copyReport(msg))
	case actionDoneMsg:
		if msg.bad {
			m.sayBad(msg.text)
		} else {
			m.say(msg.text)
		}
	case killDoneMsg:
		if s, bad := killReport(msg); bad {
			m.sayBad(s)
		} else {
			m.say(s)
		}
	case tea.BackgroundColorMsg:
		if m.autoTheme {
			mode := theme.Dark
			if !msg.IsDark() {
				mode = theme.Light
			}
			m.termBg = msg.Color
			m.th = theme.New(mode, m.th.Depth, m.th.Glyph.Unicode).WithBackground(msg.Color)
			m.dirty = true
		}
	case tea.ColorProfileMsg:
		if m.autoColor {
			if d := depthOf(msg.Profile); d != m.th.Depth {
				m.th = theme.New(m.th.Mode, d, m.th.Glyph.Unicode).WithBackground(m.termBg) // keep the reported background
				m.dirty = true
			}
		}
	case tea.FocusMsg:
		m.eng.SetIdle(false)
	case tea.BlurMsg:
		m.eng.SetIdle(true)
	case tea.KeyPressMsg:
		return m, m.onKey(msg)
	case tea.MouseWheelMsg:
		if m.slow != nil {
			m.slow.move(map[tea.MouseButton]int{tea.MouseWheelUp: -1, tea.MouseWheelDown: 1}[msg.Button])
			m.dirty = true
			return m, nil
		}
		switch msg.Button {
		case tea.MouseWheelUp:
			m.moveSel(-3)
		case tea.MouseWheelDown:
			m.moveSel(3)
		}
	case tea.MouseMotionMsg:
		if msg.Button == tea.MouseLeft && m.dragging {
			m.dragTo(msg.X)
			return m, nil
		}
	case tea.MouseReleaseMsg:
		m.dragging = false
	case tea.MouseClickMsg:
		if m.slow != nil {
			if msg.Button == tea.MouseLeft {
				m.slowClick(msg.X, msg.Y)
			}
			return m, nil
		}
		if msg.Button == tea.MouseLeft && m.scrub(msg.X, msg.Y) {
			m.dragging = true // keep scrubbing while the button is held
			return m, nil
		}
		if msg.Button == tea.MouseLeft && msg.Y == m.diag.y && msg.Y > 0 {
			m.selectCulprit() // a click on the what's wrong line, like w
			return m, nil
		}
		if msg.Button == tea.MouseLeft && msg.Y >= m.tileY0 && msg.Y < m.tileY1 && m.w >= 4 {
			m.chart, m.dirty = min(3, msg.X/(m.w/4)), true // a click on a tile opens its chart
			return m, nil
		}
		t := &m.tbl
		if i := t.off + msg.Y - t.bodyY; msg.Button == tea.MouseLeft && msg.Y >= t.bodyY && msg.Y < t.bodyY+t.bodyH && i < len(t.rows) {
			if t.rows[i].id == t.sel && t.rows[i].group { // clicking the selected group opens it
				m.toggleOpen(t.rows[i], t.rows[i].open)
			}
			t.sel, t.picked, m.dirty = t.rows[i].id, true, true
		}
	}
	return m, nil
}

// key handles one key press. While the filter is open, typing goes to the filter.
func (m *Model) onKey(k tea.KeyPressMsg) tea.Cmd {
	t := &m.tbl
	m.dirty = true
	if k.String() == "ctrl+c" {
		return tea.Quit
	}
	if t.filtering {
		switch k.String() {
		case "enter":
			t.filtering = false
		case "esc":
			t.filtering, t.v.filter, t.viewMoved = false, "", true
		case "backspace":
			if r := []rune(t.v.filter); len(r) > 0 {
				t.v.filter, t.viewMoved = string(r[:len(r)-1]), true
			}
		case "ctrl+u":
			t.v.filter, t.viewMoved = "", true
		default:
			if k.Text != "" && k.Mod&^tea.ModShift == 0 {
				t.v.filter, t.viewMoved = t.v.filter+k.Text, true
			}
		}
		return nil
	}
	if m.help != nil {
		return m.helpKey(k)
	}
	if m.palette != nil {
		return m.paletteKey(k)
	}
	if m.kill != nil {
		return m.killKey(k)
	}
	if m.action != nil {
		return m.actionKey(k)
	}
	if m.copy != nil {
		return m.copyKey(k)
	}
	if m.insp != nil {
		m.inspKey(k)
		return nil
	}
	if m.slow != nil {
		m.slowKey(k)
		return nil
	}
	if k.String() == "?" {
		m.help = &helpState{}
		return nil
	}
	if k.String() == ":" && !m.comparing {
		m.palette = &paletteState{}
		return nil
	}
	if m.pending != "" {
		m.markKey(k.String())
		return nil
	}
	if m.comparing && k.String() != "esc" && k.String() != "c" && k.String() != "q" {
		return nil // the overlay is modal: esc or c closes it
	}
	if k.String() == "c" {
		m.toggleCompare()
		return nil
	}
	if m.rewindKey(k.String()) {
		return nil
	}
	half := max(1, t.bodyH/2)
	switch k.String() {
	case "q":
		return tea.Quit
	case "w":
		m.selectCulprit()
	case "i":
		m.openSlowdowns()
	case "f":
		m.toggleFollow()
	case "y":
		m.openCopy()
	case "o":
		return m.openInspect()
	case "x":
		m.openKill()
	case "K":
		m.openAction(actSignal)
	case "r":
		m.openAction(actRenice)
	case "space":
		m.toggleTag()
	case "1", "2", "3", "4":
		m.chart, m.dirty = int(k.String()[0]-'1'), true
	case "j", "down":
		m.moveSel(1)
	case "k", "up":
		m.moveSel(-1)
	case "g", "home":
		m.moveSel(-len(t.rows))
	case "G", "end":
		m.moveSel(len(t.rows))
	case "ctrl+d", "pgdown":
		m.moveSel(half)
	case "ctrl+u", "pgup":
		m.moveSel(-half)
	case "a":
		t.v.group, t.v.tree, t.viewMoved = !t.v.group || t.v.tree, false, true
	case "t":
		t.v.tree, t.viewMoved = !t.v.tree, true
	case "s":
		for range numSortCols { // skip columns not on screen: a sort you cannot see is a puzzle
			t.v.sort = (t.v.sort + 1) % numSortCols
			if t.shown == nil || t.shown[t.v.sort] {
				break
			}
		}
		t.v.desc, t.viewMoved = t.v.sort.descByDefault(), true
	case "S":
		t.v.desc, t.viewMoved = !t.v.desc, true
	case "/":
		t.filtering = true
	case "enter", "l", "right":
		if i := m.selIndex(); i >= 0 && t.rows[i].group {
			m.toggleOpen(t.rows[i], k.String() == "enter" && t.rows[i].open) // enter toggles; l only opens
		} else if i >= 0 && k.String() == "enter" && m.size() != Wide {
			m.detailsOpen = !m.detailsOpen // no room beside the list: details open over it
		}
	case "h", "left":
		if i := m.selIndex(); i >= 0 {
			r := t.rows[i]
			if r.depth > 0 { // on a child: close its group and select it
				for j := i; j >= 0; j-- {
					if t.rows[j].group {
						m.toggleOpen(t.rows[j], true)
						t.sel, t.picked = t.rows[j].id, true
						break
					}
				}
			} else if r.group {
				m.toggleOpen(r, true)
			}
		}
	case "esc":
		if m.comparing {
			m.comparing = false
		} else if m.detailsOpen {
			m.detailsOpen = false
		} else if m.rw.on {
			m.goLive()
		} else if t.follow != "" {
			m.stopFollow("")
		} else if t.v.filter != "" {
			t.v.filter, t.viewMoved = "", true
		} else if len(m.tags) > 0 {
			m.tags = nil // untag everything
		}
	}
	return nil
}

// toggleOpen opens a group, or closes it when closeIt is set.
func (m *Model) toggleOpen(r row, closeIt bool) {
	t := &m.tbl
	if closeIt {
		delete(t.v.expanded, r.id)
	} else {
		t.v.expanded[r.id] = true
	}
	t.viewMoved, m.dirty = true, true
}

func (m *Model) size() Size { return classify(m.w, m.h) }

func depthOf(p colorprofile.Profile) theme.Depth {
	switch p {
	case colorprofile.TrueColor:
		return theme.TrueColor
	case colorprofile.ANSI256:
		return theme.ANSI256
	case colorprofile.ANSI:
		return theme.ANSI16
	}
	return theme.NoColor
}

func (m *Model) View() tea.View {
	if m.dirty {
		m.frameAt, m.animating = time.Now(), false
		if m.frameOnly && m.redraw.ok {
			m.view = m.renderMoving()
		} else {
			m.view = m.render()
		}
		m.dirty, m.frameOnly = false, false
	}
	v := tea.NewView(m.view)
	v.AltScreen = true
	v.ReportFocus = true
	if !m.opts.NoMouse {
		v.MouseMode = tea.MouseModeCellMotion
	}
	v.WindowTitle = "procstream"
	if !m.autoTheme && (m.th.Depth == theme.TrueColor || m.th.Depth == theme.ANSI256) {
		// a chosen theme brings its own background, so light on a dark terminal stays readable;
		// the terminal's own colours come back on exit
		v.BackgroundColor, v.ForegroundColor = m.th.Bg, m.th.FG
	}
	return v
}

func (m *Model) render() string {
	c := m.canvas
	c.Reset(m.w, m.h)
	m.redraw.ok = false
	if m.w == 0 || m.h == 0 {
		return ""
	}
	if classify(m.w, m.h) == TooSmall {
		m.drawTooSmall(c)
		return c.String()
	}
	m.drawDeck(c)
	return c.String()
}

func (m *Model) drawTooSmall(c *draw.Canvas) {
	lines := []string{"ProcStream needs 80x24", fmt.Sprintf("this is %dx%d", m.w, m.h)}
	y := max(0, m.h/2-1)
	for i, l := range lines {
		st := draw.Style{FG: m.th.FG, Attr: draw.Bold}
		if i > 0 {
			st = draw.Style{FG: m.th.Muted}
		}
		x := max(0, (m.w-len(l))/2)
		c.Text(x, y+i, m.w-x, l, st, m.th.Glyph.Ellipsis)
	}
}

// Run starts sampling and the UI, and returns when the user quits or ctx ends.
func Run(ctx context.Context, eng *engine.Engine, static collector.Static, opts Options) error {
	mode := theme.Dark
	if strings.EqualFold(opts.Theme, "light") {
		mode = theme.Light
	}
	if (opts.Color == "" || opts.Color == "auto") && theme.NoColorEnv(os.Environ()) {
		opts.Color = "none" // NO_COLOR holds even when the terminal later says it has colour
	}
	th, err := theme.Detect(mode, opts.Color)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	updates, unsubscribe := eng.Subscribe(engine.Want{System: true, Procs: true})
	defer unsubscribe()
	go eng.Run(ctx)

	progOpts := []tea.ProgramOption{tea.WithContext(ctx)}
	if !(opts.Color == "" || opts.Color == "auto") {
		progOpts = append(progOpts, tea.WithColorProfile(profileOf(th.Depth)))
	}
	m := New(eng, static, updates, th, opts)
	_, err = tea.NewProgram(m, progOpts...).Run()
	if ch := m.viewChanges(); opts.OnQuit != nil && len(ch) > 0 {
		opts.OnQuit(ch)
	}
	if err == tea.ErrProgramKilled && ctx.Err() != nil {
		return nil
	}
	return err
}

func profileOf(d theme.Depth) colorprofile.Profile {
	switch d {
	case theme.TrueColor:
		return colorprofile.TrueColor
	case theme.ANSI256:
		return colorprofile.ANSI256
	case theme.ANSI16:
		return colorprofile.ANSI
	}
	return colorprofile.Ascii
}

// IsTerminal reports whether f is an interactive terminal.
func IsTerminal(f *os.File) bool {
	fi, err := f.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}
