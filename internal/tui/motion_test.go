package tui

import (
	"math"
	"testing"
	"time"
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
