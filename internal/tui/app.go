// Package tui is the ProcStream terminal UI: a Bubble Tea program over the engine.
package tui

import (
	"context"
	"fmt"
	"os"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/knnedy/procstream/internal/collector"
	"github.com/knnedy/procstream/internal/engine"
	"github.com/knnedy/procstream/internal/theme"
	"github.com/knnedy/procstream/internal/tui/draw"
)

// Options are the user's display choices.
type Options struct {
	Theme    string // auto, dark or light
	Color    string // auto, truecolor, 256, 16 or none
	NoMouse  bool
	NoMotion bool
}

// Size is the layout class from DESIGN.md.
type Size int

const (
	TooSmall Size = iota // under 80x24
	Compact              // 80-119 columns or under 40 rows
	Wide                 // 120+ columns and 40+ rows
)

func classify(w, h int) Size {
	switch {
	case w < 80 || h < 24:
		return TooSmall
	case w >= 120 && h >= 40:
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
}

// New builds the model; th is the starting theme until the terminal reports its background.
func New(eng *engine.Engine, static collector.Static, updates <-chan engine.Update, th theme.Theme, opts Options) *Model {
	return &Model{
		eng: eng, static: static, updates: updates, opts: opts, th: th,
		autoTheme: opts.Theme == "" || opts.Theme == "auto",
		autoColor: opts.Color == "" || opts.Color == "auto",
		canvas:    draw.New(0, 0), dirty: true,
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
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h, m.dirty = msg.Width, msg.Height, true
	case updateMsg:
		m.dirty = true
		return m, m.waitUpdate()
	case tea.BackgroundColorMsg:
		if m.autoTheme {
			mode := theme.Dark
			if !msg.IsDark() {
				mode = theme.Light
			}
			m.th = theme.New(mode, m.th.Depth, m.th.Glyph.Unicode).WithBackground(msg.Color)
			m.dirty = true
		}
	case tea.ColorProfileMsg:
		if m.autoColor {
			if d := depthOf(msg.Profile); d != m.th.Depth {
				m.th = theme.New(m.th.Mode, d, m.th.Glyph.Unicode)
				m.dirty = true
			}
		}
	case tea.FocusMsg:
		m.eng.SetIdle(false)
	case tea.BlurMsg:
		m.eng.SetIdle(true)
	case tea.KeyPressMsg:
		switch msg.String() {
		case "q", "ctrl+c":
			return m, tea.Quit
		}
	}
	return m, nil
}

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
		m.view = m.render()
		m.dirty = false
	}
	v := tea.NewView(m.view)
	v.AltScreen = true
	v.ReportFocus = true
	if !m.opts.NoMouse {
		v.MouseMode = tea.MouseModeCellMotion
	}
	v.WindowTitle = "procstream"
	return v
}

func (m *Model) render() string {
	c := m.canvas
	c.Reset(m.w, m.h)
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

// drawDeck is the flight deck; for now a header that proves data flows (item 4 fills it in).
func (m *Model) drawDeck(c *draw.Canvas) {
	s := m.eng.LatestSystem()
	host := m.static.Hostname
	c.Text(1, 0, 12, "procstream", draw.Style{FG: m.th.Accent, Attr: draw.Bold}, "")
	c.Text(13, 0, m.w-14, strings.TrimSpace(host+"  cpu "+draw.Percent(s.CPU)+"  mem "+draw.Size(s.MemUsed)), draw.Style{FG: m.th.Sub}, m.th.Glyph.Ellipsis)
}

// Run starts sampling and the UI, and returns when the user quits or ctx ends.
func Run(ctx context.Context, eng *engine.Engine, static collector.Static, opts Options) error {
	mode := theme.Dark
	if strings.EqualFold(opts.Theme, "light") {
		mode = theme.Light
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
	_, err = tea.NewProgram(New(eng, static, updates, th, opts), progOpts...).Run()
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
