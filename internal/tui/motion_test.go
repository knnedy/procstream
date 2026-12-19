package tui

import (
	"context"
	"math"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestEaseMovesOutFastAndSettles(t *testing.T) {
	m := testModel()
	m.frameAt = t0
	if v := m.ease("cpu", 20, 2); v != 20 {
		t.Fatalf("a first value shows as it is: %v", v)
	}
	m.frameAt = t0.Add(time.Second)
	if v := m.ease("cpu", 80, 2); v != 20 || !m.animating {
		t.Fatalf("a new target starts from where it was: %v", v)
	}
	m.frameAt = t0.Add(time.Second + easeFor/2)
	mid := m.ease("cpu", 80, 2)
	if mid <= 50 || mid >= 80 {
		t.Fatalf("ease-out passes the halfway value by half time: %v", mid)
	}
	m.animating = false
	m.frameAt = t0.Add(time.Second + easeFor)
	if v := m.ease("cpu", 80, 2); v != 80 || m.animating {
		t.Fatalf("settled at the target and stopped: %v %v", v, m.animating)
	}
	if v := m.ease("cpu", 81, 2); v != 81 || m.animating {
		t.Fatal("a change too small to see jumps, costing no frames")
	}
}

func TestNoEasingInRewindOrWithNoMotion(t *testing.T) {
	m := testModel()
	m.opts.NoMotion = true
	m.ease("cpu", 10, 1)
	if v := m.ease("cpu", 90, 1); v != 90 || m.frameCmd() != nil {
		t.Fatal("--no-motion jumps and never starts the frame clock")
	}
	m.opts.NoMotion = false
	m.mo.rewind = true
	if v := m.ease("cpu", 30, 1); v != 30 {
		t.Fatal("rewind jumps: scrubbing must be instant")
	}
	if v := m.ease("x", math.NaN(), 1); !math.IsNaN(v) {
		t.Fatal("unavailable stays unavailable")
	}
}

func TestFrameClockStopsWhenNothingMoves(t *testing.T) {
	m := testModel()
	if m.frameCmd() == nil || m.frameCmd() != nil {
		t.Fatal("one clock at a time")
	}
	m.animating = true
	if m.onFrame() == nil {
		t.Fatal("keeps ticking while a value moves")
	}
	m.animating = false
	if m.onFrame() != nil {
		t.Fatal("stops once everything settled")
	}
}

// TestMotionFramesMatchAFullRedraw: a motion frame redraws only the tiles and core bars, and
// must leave exactly the screen a full redraw at that moment would.
func TestMotionFramesMatchAFullRedraw(t *testing.T) {
	for _, size := range [][2]int{{160, 48}, {80, 24}} {
		_, eng, static := playDemo()
		m := New(eng, static, nil, testModel().th, Options{})
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		m.frameAt = time.Now()
		m.render() // what the eased values start from
		eng.SampleSystem(context.Background())
		eng.SampleProcs(context.Background())
		start := time.Now()
		m.frameAt = start
		m.render()
		if !m.animating || !m.redraw.ok {
			t.Fatalf("%v: a new sample starts motion (%v) on an uncovered screen (%v)", size, m.animating, m.redraw.ok)
		}
		m.frameAt = start.Add(easeFor / 3)
		moving := m.renderMoving()
		full := m.render()
		if moving != full {
			t.Fatalf("%v: the motion frame differs from a full redraw:\n%s", size, firstDiff(ansi.Strip(full), ansi.Strip(moving)))
		}
		press(m, "?")
		m.render()
		if m.redraw.ok {
			t.Fatal("with help open a motion frame must redraw everything")
		}
	}
}

func TestAFrameWithNothingMovingDrawsNothing(t *testing.T) {
	m := testModel()
	m.animating, m.dirty = false, false
	if cmd := m.onFrame(); cmd != nil || m.dirty {
		t.Fatal("a frame after everything settled must not redraw the screen")
	}
}
