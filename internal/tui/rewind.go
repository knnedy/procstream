package tui

import (
	"image/color"
	"sort"
	"time"

	"github.com/knnedy/procstream/internal/collector"
	"github.com/knnedy/procstream/internal/engine"
	"github.com/knnedy/procstream/internal/tui/draw"
)

// rewindState is the cursor into history. Off means live; on, the cursor holds its
// timestamp while sampling goes on, so "ago" grows.
type rewindState struct {
	on bool
	at time.Time
}

// note is a short message in the key bar, such as "mark a set"; it fades after noteFor.
type note struct {
	text  string
	until time.Time
	bad   bool // a failure: red, and it stays longer
}

const noteFor = 3 * time.Second

func (m *Model) say(s string) { m.note, m.dirty = note{s, time.Now().Add(noteFor), false}, true }

func (m *Model) sayBad(s string) { m.note, m.dirty = note{s, time.Now().Add(3 * noteFor), true}, true }

// setMark names the moment shown (the cursor, or now) with a letter.
func (m *Model) setMark(r rune) {
	at := m.eng.LatestSystem().At
	if m.rw.on {
		at = m.rw.at
	}
	if m.marks == nil {
		m.marks = map[rune]time.Time{}
	}
	m.marks[r] = at
	m.say("mark " + string(r) + " at " + clock(at))
}

// jumpMark moves the cursor to a mark, or says why it cannot.
func (m *Model) jumpMark(r rune) {
	at, ok := m.marks[r]
	switch {
	case !ok:
		m.say("no mark " + string(r))
	case at.Before(m.eng.LatestSystem().At.Add(-m.historySpan())):
		delete(m.marks, r)
		m.say("mark " + string(r) + " is older than the history")
	default:
		m.rewindTo(at)
	}
}

// markKey finishes "m" or "'" with a letter; anything else cancels.
func (m *Model) markKey(k string) {
	p := m.pending
	m.pending, m.dirty = "", true
	r := []rune(k)
	if len(r) != 1 || r[0] < 'a' || r[0] > 'z' {
		return
	}
	if p == "m" {
		m.setMark(r[0])
	} else {
		m.jumpMark(r[0])
	}
}

// drawMarks puts each mark's letter on a time strip's row at its moment.
func (m *Model) drawMarks(c *draw.Canvas, s timeStrip, y int) {
	for r, at := range m.marks {
		x := s.x + s.w - 1 - int(s.end.Sub(at)*time.Duration(s.w)/s.span)
		if x >= s.x && x < s.x+s.w && !at.After(s.end) {
			c.Set(x, y, string(r), draw.Style{FG: m.th.Time, Attr: draw.Bold | draw.Reverse})
		}
	}
}

// moment is what one frame shows: the live sample or the cursor's, with everything read
// from that same instant so no panel mixes two times.
type moment struct {
	rewind bool
	at     time.Time // the instant shown: the cursor's sample, or the latest
	live   time.Time // the latest sample, the right edge of history
	sys    engine.SystemSample
	procs  engine.ProcSnapshot
	all    []engine.SystemSample  // the whole history, oldest first
	alive  map[collector.Key]bool // processes alive now, for "gone now" in rewind
}

// timeStrip is a row range where a click or drag picks a moment: the big chart or the history bar.
type timeStrip struct {
	x, w, y0, y1 int
	span         time.Duration
	end          time.Time
}

func (s timeStrip) hit(x, y int) (time.Time, bool) {
	if s.w <= 0 || y < s.y0 || y >= s.y1 || x < s.x || x >= s.x+s.w {
		return time.Time{}, false
	}
	per := s.span / time.Duration(s.w)
	return s.end.Add(-time.Duration(s.x+s.w-1-x) * per), true
}

// momentNow resolves the moment for this frame.
func (m *Model) momentNow() moment {
	live := m.eng.LatestSystem()
	mo := moment{at: live.At, live: live.At, sys: live, procs: m.eng.LatestProcs()}
	mo.all = m.eng.SystemHistory(live.At.Add(-m.historySpan()), live.At)
	if !m.rw.on || len(mo.all) == 0 {
		m.rw.on = false
		return mo
	}
	i := sampleIndex(mo.all, m.rw.at)
	mo.rewind, mo.sys, mo.at = true, mo.all[i], mo.all[i].At
	m.rw.at = mo.at // a cursor older than history slides to the oldest sample
	if p, ok := m.eng.ProcsAt(mo.at); ok {
		mo.procs = p
	} else {
		mo.procs = engine.ProcSnapshot{At: mo.at}
	}
	mo.alive = make(map[collector.Key]bool, len(m.eng.LatestProcs().Procs))
	for _, p := range m.eng.LatestProcs().Procs {
		mo.alive[p.Key] = true
	}
	return mo
}

// sampleIndex is the last sample at or before t, or the first when t is older than all.
func sampleIndex(all []engine.SystemSample, t time.Time) int {
	i := sort.Search(len(all), func(i int) bool { return all[i].At.After(t) })
	return max(0, i-1)
}

// rewindTo puts the cursor at t, entering rewind if needed; a moment at or after the
// newest sample freezes there.
func (m *Model) rewindTo(t time.Time) {
	all := m.eng.SystemHistory(m.eng.LatestSystem().At.Add(-m.historySpan()), m.eng.LatestSystem().At)
	if len(all) == 0 {
		return
	}
	m.rw.on, m.rw.at, m.dirty = true, all[sampleIndex(all, t)].At, true
	m.tbl.viewMoved = true
}

// stepRewind moves the cursor by n samples (negative is back in time).
func (m *Model) stepRewind(n int) {
	all := m.eng.SystemHistory(m.eng.LatestSystem().At.Add(-m.historySpan()), m.eng.LatestSystem().At)
	if len(all) == 0 {
		return
	}
	i := len(all) - 1
	if m.rw.on {
		i = sampleIndex(all, m.rw.at)
	}
	if i+n > len(all)-1 {
		m.goLive() // stepping past the newest sample returns to live
		return
	}
	m.rewindTo(all[max(0, i+n)].At)
}

// shiftRewind moves the cursor by d (negative is back in time).
func (m *Model) shiftRewind(d time.Duration) {
	at := m.eng.LatestSystem().At
	if m.rw.on {
		at = m.rw.at
	}
	if d > 0 && !m.rw.on {
		return // the future is not recorded yet
	}
	if at.Add(d).After(m.eng.LatestSystem().At) {
		m.goLive()
		return
	}
	m.rewindTo(at.Add(d))
}

// goLive leaves rewind.
func (m *Model) goLive() {
	m.rw, m.dirty, m.tbl.viewMoved = rewindState{}, true, true
}

// rewindKey handles the rewind keys; it reports whether k was one.
func (m *Model) rewindKey(k string) bool {
	switch k {
	case "[":
		m.stepRewind(-1)
	case "]":
		if m.rw.on {
			m.stepRewind(1)
		}
	case "{":
		m.shiftRewind(-time.Minute)
	case "}":
		m.shiftRewind(time.Minute)
	case "n":
		m.jumpSpike(1)
	case "N":
		m.jumpSpike(-1)
	case "m", "'":
		m.pending = k
	case "p":
		if m.rw.on {
			m.goLive()
		} else {
			m.rewindTo(m.eng.LatestSystem().At) // freeze: rows stop moving while you read
		}
	default:
		return false
	}
	return true
}

// scrub moves the cursor to the moment under the mouse, if it is over a time strip.
func (m *Model) scrub(x, y int) bool {
	for _, s := range m.strips {
		if _, ok := s.hit(x, y); ok {
			m.drag = s
			m.dragTo(x)
			return true
		}
	}
	return false
}

// dragTo follows a held button along the strip it went down on, off it too; the newest
// column or past it is now, so a drag can always return to live.
func (m *Model) dragTo(x int) {
	s := m.drag
	if x >= s.x+s.w-1 {
		m.goLive()
		return
	}
	t, _ := s.hit(max(x, s.x), s.y0)
	m.rewindTo(t)
}

// pick is the accent of selection and focus: amber while rewinding, so the past never
// looks live.
func (m *Model) pick() color.Color {
	if m.mo.rewind {
		return m.th.Time
	}
	return m.th.Accent
}

// clock formats a moment the way the screen shows times.
func clock(t time.Time) string { return t.Local().Format("15:04:05") }

// drawCursor marks the cursor's column in a chart body and dims everything after it.
func (m *Model) drawCursor(c *draw.Canvas, body draw.Rect, x, markY int) {
	th := m.th
	if x < body.X || x >= body.X+body.W {
		return
	}
	if x+1 < body.X+body.W {
		draw.Dim(c, draw.Rect{X: x + 1, Y: body.Y, W: body.X + body.W - x - 1, H: body.H}, th)
	}
	line, mark := th.Glyph.CursorLine, th.Glyph.Exited // ▼ points down at the moment
	for y := body.Y; y < body.Y+body.H; y++ {
		c.Set(x, y, line, draw.Style{FG: th.Time, BG: c.At(x, y).BG})
	}
	c.Set(x, markY, mark, m.bold(th.Time))
}

// exitedAt is when a process that is gone now exited, from the events after the cursor.
func (m *Model) exitedAt(k collector.Key) (time.Time, bool) {
	for _, e := range m.eng.Events(m.mo.at, m.mo.live) {
		if e.Kind == engine.Exited && e.Key == k {
			return e.At, true
		}
	}
	return time.Time{}, false
}

// gone says a row's processes have all exited since the cursor's moment.
func (m *Model) gone(r row) bool {
	if !m.mo.rewind || len(r.members) == 0 {
		return false
	}
	for _, p := range r.members {
		if m.mo.alive[p.Key] {
			return false
		}
	}
	return true
}
