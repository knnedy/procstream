package engine

import (
	"context"
	"os"
	"sync"
	"time"

	"github.com/knnedy/procstream/internal/metric"
)

// Want says which data a subscriber is showing; the engine samples only what someone wants.
type Want struct {
	System bool
	Procs  bool
}

// Update tells a subscriber that new data is ready; read it with the Latest* getters.
type Update struct {
	System bool
	Procs  bool
}

// idleFactor stretches every interval while the UI is not in front of anyone.
const idleFactor = 5

type subscriber struct {
	want Want
	ch   chan Update
}

type subs struct {
	mu   sync.Mutex
	list map[*subscriber]struct{}
	idle bool
}

// Subscribe registers interest and returns a channel of updates plus a function to cancel.
// Updates coalesce: a subscriber that falls behind gets one merged update, never a backlog.
func (e *Engine) Subscribe(w Want) (<-chan Update, func()) {
	s := &subscriber{want: w, ch: make(chan Update, 1)}
	e.subs.mu.Lock()
	if e.subs.list == nil {
		e.subs.list = map[*subscriber]struct{}{}
	}
	e.subs.list[s] = struct{}{}
	e.subs.mu.Unlock()
	return s.ch, func() {
		e.subs.mu.Lock()
		delete(e.subs.list, s)
		e.subs.mu.Unlock()
	}
}

// SetIdle slows sampling (for example while the terminal is not focused).
func (e *Engine) SetIdle(idle bool) {
	e.subs.mu.Lock()
	e.subs.idle = idle
	e.subs.mu.Unlock()
}

func (e *Engine) wanted() (w Want, idle bool) {
	e.subs.mu.Lock()
	defer e.subs.mu.Unlock()
	for s := range e.subs.list {
		w.System = w.System || s.want.System
		w.Procs = w.Procs || s.want.Procs
	}
	return w, e.subs.idle
}

func (e *Engine) notify(u Update) {
	e.subs.mu.Lock()
	defer e.subs.mu.Unlock()
	for s := range e.subs.list {
		if !(u.System && s.want.System) && !(u.Procs && s.want.Procs) {
			continue
		}
		select {
		case s.ch <- u:
		default:
			// Merge into the pending update instead of blocking the engine.
			select {
			case old := <-s.ch:
				s.ch <- Update{System: old.System || u.System, Procs: old.Procs || u.Procs}
			default:
				s.ch <- u
			}
		}
	}
}

// Run samples what subscribers want until ctx ends. With no subscribers it does no work;
// while idle every interval is idleFactor times longer.
func (e *Engine) Run(ctx context.Context) {
	tick := time.NewTicker(e.cfg.SystemEvery)
	defer tick.Stop()
	procEvery := max(1, int(e.cfg.ProcsEvery/e.cfg.SystemEvery))
	var n int
	for {
		w, idle := e.wanted()
		step := 1
		if idle {
			step = idleFactor
		}
		var u Update
		if w.System || w.Procs { // process views still need the header and lanes
			if n%step == 0 {
				if _, err := e.SampleSystem(ctx); err == nil {
					u.System = true
				}
			}
		}
		if w.Procs && n%(procEvery*step) == 0 {
			if _, err := e.SampleProcs(ctx); err == nil {
				u.Procs = true
			}
		}
		if u.System || u.Procs {
			e.notify(u)
		}
		n++
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// Usage is ProcStream's own footprint, shown in the footer.
type Usage struct {
	CPU metric.Value // percent of one core
	RSS metric.Value // bytes
}

// Self returns ProcStream's own CPU and memory from the latest process scan.
func (e *Engine) Self() Usage {
	pid := int32(os.Getpid())
	snap := e.LatestProcs()
	for _, p := range snap.Procs {
		if p.Key.PID == pid {
			return Usage{CPU: p.CPU, RSS: metric.Of(float64(p.RSS))}
		}
	}
	return Usage{CPU: metric.Unavailable("not sampled yet"), RSS: metric.Unavailable("not sampled yet")}
}
