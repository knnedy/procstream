package tui

import (
	"github.com/knnedy/procstream/internal/tui/draw"
	"math"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/knnedy/procstream/internal/metric"
)

const (
	easeFor    = 150 * time.Millisecond
	frameEvery = time.Second / 20 // three steps of a 150 ms ease: smooth enough, a third cheaper than 30
)

// easer moves one displayed value toward its target.
type easer struct {
	from, to float64
	start    time.Time
}

// at is the value at now on an ease-out cubic: fast first, settling gently.
func (e *easer) at(now time.Time) float64 {
	t := min(1, max(0, float64(now.Sub(e.start))/float64(easeFor)))
	k := 1 - math.Pow(1-t, 3)
	return e.from + (e.to-e.from)*k
}

type frameMsg struct{}

func (m *Model) motionOn() bool { return !m.opts.NoMotion && !m.mo.rewind }

// ease returns what to draw for key's value v: v itself, or a step toward it when it moved by
// at least minStep. Rewind and --no-motion jump; a change too small to see never animates.
func (m *Model) ease(key string, v, minStep float64) float64 {
	if !m.motionOn() || math.IsNaN(v) {
		delete(m.eases, key)
		return v
	}
	now := m.frameAt
	e := m.eases[key]
	if e == nil {
		m.eases[key] = &easer{from: v, to: v, start: now}
		return v
	}
	if v != e.to {
		cur := e.at(now)
		if math.Abs(v-cur) < minStep {
			e.from, e.to = v, v
		} else {
			e.from, e.to, e.start = cur, v, now
		}
	}
	if now.Sub(e.start) < easeFor {
		m.animating = true
	}
	return e.at(now)
}

// frameCmd starts the frame clock if none runs; it stops itself once nothing moves.
func (m *Model) frameCmd() tea.Cmd {
	if !m.motionOn() || m.framing {
		return nil
	}
	m.framing = true
	return tea.Tick(frameEvery, func(time.Time) tea.Msg { return frameMsg{} })
}

func (m *Model) onFrame() tea.Cmd {
	m.framing = false
	if !m.animating { // the last render settled everything: no frame to draw
		return nil
	}
	m.dirty = true
	return m.frameCmd()
}

// easeValue eases a metric that is available, leaving unavailable ones as they are.
func (m *Model) easeValue(key string, v metric.Value, minStep float64) metric.Value {
	x, ok := v.Get()
	if !ok {
		return v
	}
	return metric.Of(m.ease(key, x, minStep))
}

// movingParts is where the last full render put what motion eases: the tiles and the core
// bars. ok is false when something covers or dims them, so a frame must redraw everything.
type movingParts struct {
	ok, wide   bool
	tileY      int
	bars, hero draw.Rect // bars is empty when the big chart shows no core bars
}

// renderMoving redraws only the tiles and core bars over the last frame, for the moment
// the last full render showed; everything else on screen is unchanged between samples.
func (m *Model) renderMoving() string {
	c, sys, hist, now := m.canvas, m.mo.sys, m.mo.all, m.mo.at
	if m.redraw.wide {
		c.Clear(draw.Rect{X: 0, Y: m.tileY0, W: m.w, H: tilesWide})
		m.drawTiles(c, m.tileY0, tilesWide, sys, hist, now)
	} else {
		c.Clear(draw.Rect{X: 0, Y: m.tileY0, W: m.w, H: tilesCompact})
		m.drawCompactTiles(c, m.tileY0, sys, hist, now)
	}
	if b := m.redraw.bars; b.W > 0 {
		c.Clear(b)
		m.drawCoreBars(c, m.redraw.hero, m.coreBars(sys), b.X, b.Y, b.H-1)
	}
	return c.String()
}
