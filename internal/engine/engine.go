// Package engine samples a Collector on tiered intervals and turns counters into rates.
package engine

import (
	"context"
	"runtime"
	"sync"
	"time"

	"github.com/knnedy/procstream/internal/collector"
	"github.com/knnedy/procstream/internal/metric"
)

// Config sets sampling intervals; zero values take the defaults.
type Config struct {
	SystemEvery time.Duration    // default 1s
	ProcsEvery  time.Duration    // default 2s
	History     time.Duration    // default 30m
	Now         func() time.Time // clock for process scans; default time.Now (replays set it)
}

func (c Config) clock() func() time.Time {
	if c.Now != nil {
		return c.Now
	}
	return time.Now
}

func (c Config) withDefaults() Config {
	if c.SystemEvery <= 0 {
		c.SystemEvery = time.Second
	}
	if c.ProcsEvery <= 0 {
		c.ProcsEvery = 2 * time.Second
	}
	if c.History <= 0 {
		c.History = 30 * time.Minute
	}
	return c
}

// SystemSample is machine-wide state at one moment, with rates over the previous interval.
type SystemSample struct {
	At      time.Time
	Gap     bool         // the previous sample is too far back (suspend, clock jump); rates are unavailable
	CPU     metric.Value // busy share of all CPUs, 0..1
	Cores   []metric.Value
	Freq    metric.Value       // MHz
	Temp    metric.Value       // CPU °C
	Battery *collector.Battery // nil without one

	MemTotal, MemUsed, MemAvailable, MemCached metric.Value // bytes
	SwapTotal, SwapUsed                        metric.Value

	NetRx, NetTx        metric.Value // bytes per second
	Ifaces              []IfaceRate  // per interface, the parts of NetRx and NetTx
	DiskRead, DiskWrite metric.Value // bytes per second
	Disks               []collector.Disk
	Load                [3]metric.Value
	Uptime              metric.Value
}

// ProcSample is one process at one moment.
type ProcSample struct {
	Key     collector.Key
	PPID    int32
	Name    string
	User    string
	UID     int32
	CPU     metric.Value // percent of one core over the last interval
	RSS     uint64
	Threads int32
	State   collector.State
	Cmd     string
	// Bytes per second read and written over the last interval, or why not.
	DiskRead, DiskWrite metric.Value
	Service             string // systemd unit (Linux), empty when none
	UserService         bool
	Container           string // e.g. "docker 3f2a9c1b12ab"; empty when none
}

// Disk is read plus write, available only when both are.
func (p ProcSample) Disk() metric.Value {
	r, ok1 := p.DiskRead.Get()
	w, ok2 := p.DiskWrite.Get()
	if !ok1 || !ok2 {
		if !ok1 {
			return p.DiskRead
		}
		return p.DiskWrite
	}
	return metric.Of(r + w)
}

// IfaceRate is one network interface's traffic in bytes per second.
type IfaceRate struct {
	Name   string
	Rx, Tx metric.Value
}

// ProcSnapshot is every process at one moment.
type ProcSnapshot struct {
	At    time.Time
	Gap   bool
	Procs []ProcSample
}

// Engine owns all sampling state. Its Sample methods are not safe to call concurrently
// with each other; Run serialises them. Latest* getters are safe from any goroutine.
type Engine struct {
	c   collector.Collector
	cfg Config

	prevSys     *collector.System
	prevProcs   map[collector.Key]procPrev
	prevProcsAt time.Time
	cmds        map[collector.Key]string
	now         func() time.Time // injectable for tests

	mu    sync.RWMutex
	sys   SystemSample
	procs ProcSnapshot
	hist  *history

	subs subs

	growthMu sync.Mutex // leak watch is recomputed at most every growthEvery
	growth   map[collector.Key]float64
	growthAt time.Time
}

type procPrev struct {
	cpuTime     float64
	read, write metric.Value // cumulative bytes
}

// New returns an engine over c.
func New(c collector.Collector, cfg Config) *Engine {
	return &Engine{c: c, cfg: cfg.withDefaults(), prevProcs: map[collector.Key]procPrev{}, cmds: map[collector.Key]string{}, now: cfg.clock(), hist: newHistory(cfg.withDefaults())}
}

// gapAfter says how late a sample may be before rates across it are meaningless.
func gapAfter(every time.Duration) time.Duration { return 3*every + time.Second }

// isGap reports a suspend (monotonic time far past the interval) or a wall-clock jump.
func isGap(prev, cur time.Time, every time.Duration) bool {
	mono := cur.Sub(prev)
	wall := cur.Round(0).Sub(prev.Round(0))
	return mono > gapAfter(every) || absDur(wall-mono) > 2*time.Second
}

func absDur(d time.Duration) time.Duration {
	if d < 0 {
		return -d
	}
	return d
}

// SampleSystem reads the collector once and returns the derived sample.
func (e *Engine) SampleSystem(ctx context.Context) (SystemSample, error) {
	raw, err := e.c.System(ctx)
	if err != nil {
		return SystemSample{}, err
	}
	s := SystemSample{
		At: raw.At, Freq: raw.FreqMHz, Temp: raw.CPUTemp, Battery: raw.Battery,
		MemTotal: raw.MemTotal, MemUsed: raw.MemUsed, MemAvailable: raw.MemAvailable, MemCached: raw.MemCached,
		SwapTotal: raw.SwapTotal, SwapUsed: raw.SwapUsed,
		Disks: raw.Disks, Load: raw.Load, Uptime: raw.Uptime,
	}
	warming := metric.Unavailable("warming up")
	s.CPU, s.NetRx, s.NetTx, s.DiskRead, s.DiskWrite = warming, warming, warming, warming, warming
	for range raw.Cores {
		s.Cores = append(s.Cores, warming)
	}
	if p := e.prevSys; p != nil {
		if isGap(p.At, raw.At, e.cfg.SystemEvery) {
			s.Gap = true
			gap := metric.Unavailable("gap in sampling")
			s.CPU, s.NetRx, s.NetTx, s.DiskRead, s.DiskWrite = gap, gap, gap, gap, gap
		} else {
			dt := raw.At.Sub(p.At).Seconds()
			s.CPU = busyShare(p.CPU, raw.CPU)
			for i := range raw.Cores {
				if i < len(p.Cores) {
					s.Cores[i] = busyShare(p.Cores[i], raw.Cores[i])
				}
			}
			s.NetRx, s.NetTx = rate(p.NetRx, raw.NetRx, dt), rate(p.NetTx, raw.NetTx, dt)
			s.Ifaces = ifaceRates(p.Ifaces, raw.Ifaces, dt)
			s.DiskRead, s.DiskWrite = rate(p.DiskRead, raw.DiskRead, dt), rate(p.DiskWrite, raw.DiskWrite, dt)
		}
	}
	e.prevSys = &raw
	e.mu.Lock()
	e.sys = s
	e.hist.addSystem(s)
	e.mu.Unlock()
	return s, nil
}

// ifaceRates matches interfaces by name; one that just appeared has no rate yet.
func ifaceRates(prev, cur []collector.Iface, dt float64) []IfaceRate {
	out := make([]IfaceRate, 0, len(cur))
	for _, c := range cur {
		r := IfaceRate{Name: c.Name, Rx: metric.Unavailable("warming up"), Tx: metric.Unavailable("warming up")}
		for _, p := range prev {
			if p.Name == c.Name {
				r.Rx = rate(metric.Of(float64(p.Rx)), metric.Of(float64(c.Rx)), dt)
				r.Tx = rate(metric.Of(float64(p.Tx)), metric.Of(float64(c.Tx)), dt)
			}
		}
		out = append(out, r)
	}
	return out
}

func busyShare(prev, cur collector.CPUTimes) metric.Value {
	dt := cur.Total - prev.Total
	if dt <= 0 {
		return metric.Unavailable("no CPU time elapsed")
	}
	v := (cur.Busy - prev.Busy) / dt
	return metric.Of(min(1, max(0, v)))
}

// rate turns two cumulative counters into a per-second rate; a counter that went
// backwards was reset, so that one interval is unavailable rather than a huge number.
func rate(prev, cur metric.Value, dt float64) metric.Value {
	d := cur.Sub(prev)
	v, ok := d.Get()
	if !ok {
		return d
	}
	if v < 0 {
		return metric.Unavailable("counter reset")
	}
	if dt <= 0 {
		return metric.Unavailable("no time elapsed")
	}
	return metric.Of(v / dt)
}

// SampleProcs lists processes and derives per-process CPU from the previous scan.
func (e *Engine) SampleProcs(ctx context.Context) (ProcSnapshot, error) {
	raw, err := e.c.Processes(ctx)
	if err != nil {
		return ProcSnapshot{}, err
	}
	now := e.now()
	gap := !e.prevProcsAt.IsZero() && isGap(e.prevProcsAt, now, e.cfg.ProcsEvery)
	dt := now.Sub(e.prevProcsAt).Seconds()
	snap := ProcSnapshot{At: now, Gap: gap, Procs: make([]ProcSample, 0, len(raw))}
	next := make(map[collector.Key]procPrev, len(raw))
	ceiling := 100 * float64(max(runtime.NumCPU(), len(e.LatestSystem().Cores))) // no process can beat every core
	for _, p := range raw {
		k := p.Key()
		ps := ProcSample{Key: k, PPID: p.PPID, Name: p.Name, User: p.User, UID: p.UID, RSS: p.RSS, Threads: p.Threads, State: p.State,
			Service: p.Service, UserService: p.UserService, Container: p.Container}
		prev, seen := e.prevProcs[k]
		switch {
		case gap:
			ps.CPU = metric.Unavailable("gap in sampling")
		case seen && dt > 0:
			ps.CPU = metric.Of(min(ceiling, max(0, (p.CPUTime-prev.cpuTime)/dt*100)))
		case !e.prevProcsAt.IsZero() && p.Start >= e.prevProcsAt.UnixMilli():
			// Started since the last scan: its whole CPU time belongs to this interval.
			life := float64(now.UnixMilli()-p.Start) / 1000
			ps.CPU = metric.Of(min(ceiling, max(0, p.CPUTime/max(life, 0.001)*100)))
		default:
			ps.CPU = metric.Unavailable("warming up")
		}
		warm := metric.Unavailable("warming up")
		ps.DiskRead, ps.DiskWrite = warm, warm
		switch {
		case !p.DiskRead.OK():
			ps.DiskRead, ps.DiskWrite = p.DiskRead, p.DiskWrite
		case gap:
			ps.DiskRead, ps.DiskWrite = metric.Unavailable("gap in sampling"), metric.Unavailable("gap in sampling")
		case seen && dt > 0:
			ps.DiskRead, ps.DiskWrite = rate(prev.read, p.DiskRead, dt), rate(prev.write, p.DiskWrite, dt)
		}
		cmd, ok := e.cmds[k]
		if !ok {
			cmd, _ = e.c.Cmdline(ctx, p.PID)
			e.cmds[k] = cmd
		}
		ps.Cmd = cmd
		next[k] = procPrev{cpuTime: p.CPUTime, read: p.DiskRead, write: p.DiskWrite}
		snap.Procs = append(snap.Procs, ps)
	}
	for k := range e.cmds {
		if _, ok := next[k]; !ok {
			delete(e.cmds, k)
		}
	}
	e.prevProcs, e.prevProcsAt = next, now
	e.mu.Lock()
	e.procs = snap
	e.hist.addSnapshot(snap)
	e.mu.Unlock()
	return snap, nil
}

// HistorySpan is how far back history reaches.
func (e *Engine) HistorySpan() time.Duration { return e.cfg.History }

// Intervals are how often the system and processes are sampled.
func (e *Engine) Intervals() (system, procs time.Duration) {
	return e.cfg.SystemEvery, e.cfg.ProcsEvery
}

// LatestSystem returns the most recent system sample.
func (e *Engine) LatestSystem() SystemSample {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.sys
}

// LatestProcs returns the most recent process snapshot.
func (e *Engine) LatestProcs() ProcSnapshot {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.procs
}

// SystemHistory returns stored system samples in [from, to], oldest first.
func (e *Engine) SystemHistory(from, to time.Time) []SystemSample {
	e.mu.RLock()
	defer e.mu.RUnlock()
	var out []SystemSample
	for i := 0; i < e.hist.sys.len(); i++ {
		s := e.hist.sys.at(i)
		if !s.At.Before(from) && !s.At.After(to) {
			out = append(out, s)
		}
	}
	return out
}

// ProcsAt returns the process snapshot in effect at t (the last one at or before it).
func (e *Engine) ProcsAt(t time.Time) (ProcSnapshot, bool) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	i := e.hist.snapIndexAt(t)
	if i < 0 {
		return ProcSnapshot{}, false
	}
	return e.hist.expand(e.hist.snaps.at(i)), true
}

// ProcCPU returns one process's CPU over [from, to], for sparklines and details.
func (e *Engine) ProcCPU(k collector.Key, from, to time.Time) []Point {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.hist.cpuSeries(k, from, to)
}

// ProcRSS returns one process's memory over [from, to], for the details panel.
func (e *Engine) ProcRSS(k collector.Key, from, to time.Time) []Point {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.hist.rssSeries(k, from, to)
}

// Events returns process starts and exits in [from, to], oldest first.
func (e *Engine) Events(from, to time.Time) []Event {
	e.mu.RLock()
	defer e.mu.RUnlock()
	var out []Event
	for i := 0; i < e.hist.events.len(); i++ {
		ev := e.hist.events.at(i)
		if !ev.At.Before(from) && !ev.At.After(to) {
			out = append(out, ev)
		}
	}
	return out
}

// Peak returns the highest CPU% and memory seen for a process, while history remembers it.
func (e *Engine) Peak(k collector.Key) (cpu float64, rss uint64, ok bool) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	id, ok := e.hist.ids[k]
	if !ok {
		return 0, 0, false
	}
	in := e.hist.info[id]
	return float64(in.peakCPU), in.peakRSS, true
}

// ProcCPUMany is ProcCPU for many processes at once, for the table's history column.
func (e *Engine) ProcCPUMany(keys []collector.Key, from, to time.Time) map[collector.Key][]Point {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.hist.cpuSeriesMany(keys, from, to)
}
