package tui

import (
	"fmt"
	"image/color"
	"strings"
	"time"

	"github.com/knnedy/procstream/internal/collector"
	"github.com/knnedy/procstream/internal/engine"
	"github.com/knnedy/procstream/internal/theme"
	"github.com/knnedy/procstream/internal/tui/draw"
)

// What's wrong: each condition turns on at its first threshold and off below the second,
// averaged over the last diagWindow, so the line never flickers.
const (
	diagWindow       = 10 * time.Second
	rewindWindow     = 3 * time.Second
	cpuOn, cpuOff    = 0.75, 0.60
	memOn, memOff    = 0.90, 0.85
	swapOn, swapOff  = 0.50, 0.40
	diskOn, diskOff  = 50 << 20, 30 << 20 // bytes per second, read plus write
	hotOn, hotOff    = 90.0, 85.0         // CPU °C: where most chips start to slow themselves
	batOn, batOff    = 10.0, 12.0         // battery percent left while draining
	memUrgent        = 0.95               // memory this full outranks CPU
	diagMinFamilyCPU = 10.0               // a family below this is not worth naming
)

type diagKind int

const (
	diagCPU diagKind = iota
	diagMem
	diagDisk
	diagHot
	diagBat
	numDiag
)

// diagState is what the line remembers between frames.
// diagKey is what the line depends on; diagMemo keeps the last line drawn for it.
type diagKey struct {
	sys, procs time.Time
	rewind     bool
	mode       theme.Mode
	depth      theme.Depth
	unicode    bool
}

type diagMemo struct {
	key     diagKey
	tag     string
	text    []seg
	culprit collector.Key
	ok      bool
}

type diagState struct {
	on      [numDiag]bool
	since   [numDiag]time.Time
	culprit collector.Key // what w (or a click on the line) selects; zero when none
	y       int           // the row the line was drawn on, for the mouse
}

// family is a process with every descendant that belongs to the same app.
type family struct {
	root    engine.ProcSample
	members int
	cpu     float64
	rss     uint64
	growth  float64
	disk    float64 // bytes per second, of the members that can be read
}

// sessionNames are parents that host unrelated apps: shells, terminals, desktops, service
// managers. A family stops below them, so "ptyxis" never owns everything typed into it.
var sessionNames = map[string]bool{
	"systemd": true, "init": true, "launchd": true, "kthreadd": true, "bwrap": true,
	"gnome-shell": true, "gnome-session-binary": true, "plasmashell": true, "kwin_wayland": true,
	"kwin_x11": true, "Xwayland": true, "Xorg": true, "sshd": true, "sshd-session": true, "login": true,
	"ptyxis": true, "ptyxis-agent": true, "gnome-terminal-server": true, "konsole": true, "kitty": true,
	"alacritty": true, "wezterm-gui": true, "foot": true, "xterm": true, "tmux: server": true, "tmux": true,
	"screen": true, "bash": true, "zsh": true, "fish": true, "sh": true, "dash": true, "nu": true,
	"Terminal": true, "iTerm2": true, "explorer.exe": true, "services.exe": true, "svchost.exe": true,
	"wininit.exe": true, "winlogon.exe": true, "cmd.exe": true, "powershell.exe": true, "pwsh.exe": true,
	"WindowsTerminal.exe": true, "OpenConsole.exe": true, "conhost.exe": true,
}

// families groups processes under their app's top process.
func families(procs []engine.ProcSample, growth map[collector.Key]float64) map[collector.Key]*family {
	byPID := make(map[int32]engine.ProcSample, len(procs))
	for _, p := range procs {
		byPID[p.Key.PID] = p
	}
	rootOf := func(p engine.ProcSample) engine.ProcSample {
		for range 64 { // a cycle in a stale snapshot must not hang us
			parent, ok := byPID[p.PPID]
			if !ok || parent.Key.PID <= 1 || parent.UID != p.UID || sessionNames[parent.Name] {
				break
			}
			p = parent
		}
		return p
	}
	out := map[collector.Key]*family{}
	for _, p := range procs {
		r := rootOf(p)
		f := out[r.Key]
		if f == nil {
			f = &family{root: r}
			out[r.Key] = f
		}
		f.members++
		f.cpu += p.CPU.Or(0)
		f.rss += p.RSS
		f.growth += growth[p.Key]
		f.disk += p.Disk().Or(0)
	}
	return out
}

func top(fs map[collector.Key]*family, by func(*family) float64) *family {
	var best *family
	for _, f := range fs {
		if best == nil || by(f) > by(best) || (by(f) == by(best) && f.root.Key.PID < best.root.Key.PID) {
			best = f
		}
	}
	return best
}

// recent averages f over the samples in the last diagWindow.
func recent(hist []engine.SystemSample, now time.Time, win time.Duration, f func(engine.SystemSample) (float64, bool)) (float64, bool) {
	sum, n := 0.0, 0
	for _, s := range hist {
		if d := now.Sub(s.At); d >= 0 && d <= win { // never after the moment shown
			if v, ok := f(s); ok {
				sum += v
				n++
			}
		}
	}
	if n == 0 {
		return 0, false
	}
	return sum / float64(n), true
}

// hysteresis turns a condition on at on and off below off, remembering since when.
func (d *diagState) hysteresis(k diagKind, v float64, ok bool, on, off float64, now time.Time) {
	was := d.on[k]
	d.on[k] = ok && (v >= on || (was && v >= off))
	if d.on[k] && !was {
		d.since[k] = now
	}
}

// diagnose updates the line's state and returns its tag and sentence; an empty tag means
// all is well and the sentence is the calm summary.
func (m *Model) diagnose(s engine.SystemSample, hist []engine.SystemSample, procs []engine.ProcSample) (string, []seg) {
	th, d, now := m.th, &m.diag, s.At
	win := diagWindow
	if m.mo.rewind {
		win = rewindWindow // one moment, judged on its own: no long average to smooth it
	}
	cpu, cpuOK := recent(hist, now, win, func(h engine.SystemSample) (float64, bool) { return h.CPU.Get() })
	mem, memOK := recent(hist, now, win, func(h engine.SystemSample) (float64, bool) { return share(h.MemUsed, h.MemTotal).Get() })
	disk, diskOK := recent(hist, now, win, func(h engine.SystemSample) (float64, bool) {
		r, ok1 := h.DiskRead.Get()
		w, ok2 := h.DiskWrite.Get()
		return r + w, ok1 && ok2
	})
	swap, swapOK := share(s.SwapUsed, s.SwapTotal).Get()
	temp, tempOK := recent(hist, now, win, func(h engine.SystemSample) (float64, bool) { return h.Temp.Get() })
	d.hysteresis(diagHot, temp, tempOK, hotOn, hotOff, now)
	bat := s.Battery
	draining := bat != nil && bat.State == collector.Discharging
	if draining {
		d.hysteresis(diagBat, -bat.Percent, true, -batOn, -batOff, now) // low is bad: compare negated
	} else {
		d.on[diagBat] = false
	}
	hot := seg{}
	if d.on[diagHot] {
		hot = seg{" " + th.Glyph.Dot + " " + m.degrees(temp), m.bold(m.tempColor(temp))}
	}
	d.hysteresis(diagCPU, cpu, cpuOK, cpuOn, cpuOff, now)
	d.hysteresis(diagDisk, disk, diskOK, diskOn, diskOff, now)
	wasMem := d.on[diagMem]
	d.hysteresis(diagMem, mem, memOK, memOn, memOff, now)
	if swapOK && (swap >= swapOn || (wasMem && swap >= swapOff)) && !d.on[diagMem] {
		d.on[diagMem], d.since[diagMem] = true, now
	}

	fams := families(procs, m.tbl.v.growth)
	cores := float64(max(1, len(s.Cores)))
	d.culprit = collector.Key{}
	dot := " " + th.Glyph.Dot + " "
	muted := m.st(th.Muted)
	order := []diagKind{diagCPU, diagMem, diagDisk, diagHot, diagBat}
	if memOK && mem >= memUrgent {
		order = []diagKind{diagMem, diagCPU, diagDisk, diagHot, diagBat}
	}
	for _, k := range order {
		if !d.on[k] {
			continue
		}
		switch k {
		case diagCPU:
			f := top(fams, func(f *family) float64 { return f.cpu })
			if f == nil || f.cpu < diagMinFamilyCPU {
				return "CPU", []seg{{fmt.Sprintf("the CPU is %.0f%% busy, spread over many processes", cpu*100), m.st(th.Sub)}, hot}
			}
			d.culprit = f.root.Key
			out := append(m.familyName(f), seg{" is using ", m.st(th.Sub)},
				seg{fmt.Sprintf("%.1f of %.0f cores", f.cpu/100, cores), m.bold(th.CPU(min(1, f.cpu/100/cores)))})
			out = append(out, hot)
			if f.root.Key.Start > 0 {
				out = append(out, seg{dot + "started " + draw.Ago(now.Sub(time.UnixMilli(f.root.Key.Start))), muted})
			}
			return "CPU", out
		case diagMem:
			full := seg{dot + fmt.Sprintf("memory %.0f%% full", mem*100), muted}
			if swapOK && swap >= swapOff {
				full.text += fmt.Sprintf(dot+"swap %.0f%%", swap*100)
			}
			if f := top(fams, func(f *family) float64 { return f.growth }); f != nil && f.growth > 0 {
				d.culprit = f.root.Key
				return "MEM", append(m.familyName(f), seg{" grew ", m.st(th.Sub)},
					seg{"+" + draw.Bytes(f.growth) + " in 10 min", m.bold(th.Mem)}, seg{" and is still climbing", m.st(th.Sub)}, full)
			}
			f := top(fams, func(f *family) float64 { return float64(f.rss) })
			if f == nil {
				return "MEM", []seg{{strings.TrimPrefix(full.text, dot), m.st(th.Sub)}}
			}
			d.culprit = f.root.Key
			return "MEM", append(m.familyName(f), seg{" holds ", m.st(th.Sub)}, seg{draw.Bytes(float64(f.rss)), m.bold(th.Mem)}, full)
		case diagDisk:
			r, w := s.DiskRead.Or(0), s.DiskWrite.Or(0)
			verb, rate := "reading", r
			if w > r {
				verb, rate = "writing", w
			}
			out := []seg{{"the disk is busy " + verb + " ", m.st(th.Sub)}, {draw.Bytes(rate) + "/s", m.bold(th.Disk)}}
			if f := top(fams, func(f *family) float64 { return f.disk }); ioIsDisk && f != nil && f.disk >= 0.3*(r+w) {
				d.culprit = f.root.Key // names who only when it is most of the traffic we can see
				out = append(out, seg{dot + "mostly ", muted})
				out = append(out, m.familyName(f)...)
				out = append(out, seg{" at " + draw.Bytes(f.disk) + "/s", muted})
			}
			return "DISK", append(out, seg{dot + "for " + strings.TrimSuffix(draw.Ago(now.Sub(d.since[k])), " ago"), muted})
		case diagHot:
			return "HOT", []seg{{"the CPU is at ", m.st(th.Sub)}, {m.degrees(temp), m.bold(m.tempColor(temp))},
				{" while mostly idle; check the fan and vents", m.st(th.Sub)}}
		case diagBat:
			out := []seg{{"the battery is at ", m.st(th.Sub)}, {fmt.Sprintf("%.0f%%", bat.Percent), m.bold(th.Danger)}}
			if left, ok := bat.Left.Get(); ok {
				out = append(out, seg{"; about " + span(time.Duration(left)*time.Second) + " left", m.st(th.Sub)})
			}
			return "BAT", append(out, seg{dot + "plug in soon", muted})
		}
	}
	quiet := []seg{{"all quiet", muted}}
	if f := top(fams, func(f *family) float64 { return f.cpu }); f != nil && f.cpu >= 1 {
		quiet = append(quiet, seg{dot + "busiest: " + f.root.Name + fmt.Sprintf(" at %.1f of %.0f cores", f.cpu/100, cores), muted})
	}
	if n, kept := m.slowCount(now); n > 0 {
		what := " slowdowns"
		if n == 1 {
			what = " slowdown"
		}
		quiet = append(quiet, seg{dot, muted}, seg{fmt.Sprintf("%d%s", n, what), m.st(th.Time)}, seg{" in the last " + span(kept), muted})
	}
	return "", quiet
}

// familyName is "cargo (7 processes)" or just "rustc".
func (m *Model) familyName(f *family) []seg {
	out := []seg{{f.root.Name, m.bold(m.th.FG)}}
	if f.members > 1 {
		out = append(out, seg{fmt.Sprintf(" (%d processes)", f.members), m.st(m.th.Muted)})
	}
	return out
}

// drawDiagnosis draws the what's wrong line on row y.
func (m *Model) drawDiagnosis(c *draw.Canvas, y int, s engine.SystemSample, hist []engine.SystemSample) {
	th := m.th
	m.diag.y = y
	key := diagKey{s.At, m.mo.procs.At, m.mo.rewind, m.th.Mode, m.th.Depth, m.th.Glyph.Unicode}
	tag, text := m.diagMemo.tag, m.diagMemo.text
	if m.diagMemo.key != key || !m.diagMemo.ok { // same samples, same line: motion frames reuse it
		var keep diagState
		if m.mo.rewind { // the cursor's moment has no past frames: judge it fresh, keep live state
			keep, m.diag = m.diag, diagState{y: y}
		}
		tag, text = m.diagnose(s, hist, m.mo.procs.Procs)
		if m.mo.rewind {
			keep.culprit = m.diag.culprit // w selects what the cursor's moment blames
			m.diag = keep
		}
		if tag != "" && !m.mo.rewind {
			m.slowSeen = slowSeen{} // recount as soon as the trouble is over
		}
		m.diagMemo = diagMemo{key, tag, text, m.diag.culprit, true}
	}
	m.diag.culprit = m.diagMemo.culprit
	x := 1
	if tag != "" {
		up := "▲"
		if !th.Glyph.Unicode {
			up = "!"
		}
		x = m.line(c, x, y, 10, seg{fmt.Sprintf(" %s %-4s ", up, tag), draw.Style{FG: th.Time, Attr: draw.Bold | draw.Reverse}}) + 1
	}
	limit := m.w - 2
	if m.diag.culprit != (collector.Key{}) {
		kw := draw.KeycapWidth("w", "show")
		draw.Keycap(c, m.w-1-kw, y, m.w-1, "w", "show", th)
		limit = m.w - 1 - kw - 2
	}
	m.line(c, x, y, limit-x, text...)
}

// selectCulprit moves the selection to the row holding the line's culprit.
func (m *Model) selectCulprit() { m.selectKey(m.diag.culprit) }

// selectKey selects a process's own row, or the closed group holding it.
func (m *Model) selectKey(k collector.Key) {
	t := &m.tbl
	if k == (collector.Key{}) {
		return
	}
	pick := func(ok func(row) bool) bool {
		for _, r := range t.rows {
			if ok(r) {
				t.sel, t.picked, m.dirty = r.id, true, true
				return true
			}
		}
		return false
	}
	if pick(func(r row) bool { return !r.group && r.key == k }) {
		return // its own row
	}
	pick(func(r row) bool { // else the closed group holding it
		for _, p := range r.members {
			if p.Key == k {
				return true
			}
		}
		return false
	})
}

// degrees is "74°C", or "74C" without Unicode.
func (m *Model) degrees(c float64) string {
	if m.th.Glyph.Unicode {
		return fmt.Sprintf("%.0f°C", c)
	}
	return fmt.Sprintf("%.0fC", c)
}

// tempColor puts a temperature on the CPU heat ramp: 50 °C is cool, 95 °C is the top.
func (m *Model) tempColor(c float64) color.Color {
	return m.th.CPU(max(0, min(1, (c-50)/45)))
}
