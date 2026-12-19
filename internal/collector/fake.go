package collector

import (
	"context"
	"errors"
	"sync"
)

// Frame is one scripted moment for the Fake collector.
type Frame struct {
	System System
	Procs  []Proc
	Err    error // returned by System and Processes for this frame
}

// Fake plays back scripted frames: each System call advances to the next frame and
// Processes returns that frame's processes. The last frame repeats once the script ends.
type Fake struct {
	mu       sync.Mutex
	StaticV  Static
	Frames   []Frame
	Cmdlines map[int32]string
	i        int
	started  bool
	// Calls counts calls per method, so tests can check the engine does no unneeded work.
	Calls map[string]int
}

var _ Collector = (*Fake)(nil)

func (f *Fake) count(m string) {
	if f.Calls == nil {
		f.Calls = map[string]int{}
	}
	f.Calls[m]++
}

func (f *Fake) Static(context.Context) (Static, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.count("Static")
	return f.StaticV, nil
}

func (f *Fake) System(context.Context) (System, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.count("System")
	if len(f.Frames) == 0 {
		return System{}, errors.New("fake: no frames")
	}
	if f.started && f.i < len(f.Frames)-1 {
		f.i++
	}
	f.started = true
	fr := f.Frames[f.i]
	return fr.System, fr.Err
}

func (f *Fake) Processes(context.Context) ([]Proc, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.count("Processes")
	if len(f.Frames) == 0 {
		return nil, errors.New("fake: no frames")
	}
	fr := f.Frames[f.i]
	return append([]Proc(nil), fr.Procs...), fr.Err
}

func (f *Fake) Cmdline(_ context.Context, pid int32) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.count("Cmdline")
	if c, ok := f.Cmdlines[pid]; ok {
		return c, nil
	}
	return "", errors.New("fake: no cmdline")
}
