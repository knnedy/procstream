package engine

import (
	"math"
	"slices"
	"sort"
	"time"

	"github.com/knnedy/procstream/internal/collector"
	"github.com/knnedy/procstream/internal/metric"
)

// ring is a fixed-capacity buffer that overwrites its oldest item.
type ring[T any] struct {
	buf   []T
	start int
	n     int
}

func newRing[T any](capacity int) *ring[T] { return &ring[T]{buf: make([]T, max(1, capacity))} }

// push adds v and returns the item it evicted, if any.
func (r *ring[T]) push(v T) (old T, evicted bool) {
	if r.n < len(r.buf) {
		r.buf[(r.start+r.n)%len(r.buf)] = v
		r.n++
		return old, false
	}
	old = r.buf[r.start]
	r.buf[r.start] = v
	r.start = (r.start + 1) % len(r.buf)
	return old, true
}

func (r *ring[T]) len() int   { return r.n }
func (r *ring[T]) at(i int) T { return r.buf[(r.start+i)%len(r.buf)] }
func (r *ring[T]) last() (T, bool) {
	var zero T
	if r.n == 0 {
		return zero, false
	}
	return r.at(r.n - 1), true
}

// EventKind says what happened to a process.
type EventKind int

const (
	Started EventKind = iota
	Exited
)

// Event is a process starting or exiting, seen between two scans.
type Event struct {
	At   time.Time
	Kind EventKind
	Key  collector.Key
	Name string
}

// procInfo holds what never changes for a process, stored once and shared by every snapshot.
type procInfo struct {
	key      collector.Key
	ppid     int32
	name     string
	user     string
	uid      int32
	cmd      string
	service  string
	userSvc  bool
	ctr      string
	lastSeen time.Time
	peakCPU  float32 // highest CPU% seen, for deciding which events are worth showing
	peakRSS  uint64
}

// row is one process in one stored snapshot: 24 bytes instead of a full ProcSample.
type row struct {
	id          uint32
	cpu         float32 // NaN when unavailable
	rssKiB      uint32
	thrSt       uint32  // threads in the low 24 bits, state in the top 8 (no process has 16M threads)
	read, write float32 // bytes per second; NaN when unavailable
}

func f32(v metric.Value) float32 {
	if x, ok := v.Get(); ok {
		return float32(x)
	}
	return float32(math.NaN())
}

func unf32(f float32, why string) metric.Value {
	if math.IsNaN(float64(f)) {
		return metric.Unavailable(why)
	}
	return metric.Of(float64(f))
}

func packThreads(threads int32, st collector.State) uint32 {
	return uint32(min(max(threads, 0), 1<<24-1)) | uint32(st)<<24
}

func (r row) threads() int32         { return int32(r.thrSt & (1<<24 - 1)) }
func (r row) state() collector.State { return collector.State(r.thrSt >> 24) }

type storedSnap struct {
	at   time.Time
	gap  bool
	rows []row // sorted by id
}

// history keeps the last Config.History of samples, snapshots and events.
type history struct {
	sys    *ring[SystemSample]
	snaps  *ring[storedSnap]
	events *ring[Event]
	ids    map[collector.Key]uint32
	info   map[uint32]*procInfo
	nextID uint32
}

func newHistory(cfg Config) *history {
	return &history{
		sys:    newRing[SystemSample](int(cfg.History / cfg.SystemEvery)),
		snaps:  newRing[storedSnap](int(cfg.History / cfg.ProcsEvery)),
		events: newRing[Event](4096),
		ids:    map[collector.Key]uint32{},
		info:   map[uint32]*procInfo{},
	}
}

func (h *history) addSystem(s SystemSample) { h.sys.push(s) }

// addSnapshot stores snap compactly and returns the start/exit events since the last one.
func (h *history) addSnapshot(snap ProcSnapshot) []Event {
	prev, hadPrev := h.snaps.last()
	st := storedSnap{at: snap.At, gap: snap.Gap, rows: make([]row, 0, len(snap.Procs))}
	for _, p := range snap.Procs {
		id, ok := h.ids[p.Key]
		if !ok {
			h.nextID++
			id = h.nextID
			h.ids[p.Key] = id
			h.info[id] = &procInfo{key: p.Key, ppid: p.PPID, name: p.Name, user: p.User, uid: p.UID, cmd: p.Cmd,
				service: p.Service, userSvc: p.UserService, ctr: p.Container}
		}
		in := h.info[id]
		in.lastSeen = snap.At
		in.peakRSS = max(in.peakRSS, p.RSS)
		cpu := float32(math.NaN())
		if v, ok := p.CPU.Get(); ok {
			cpu = float32(v)
			in.peakCPU = max(in.peakCPU, cpu)
		}
		st.rows = append(st.rows, row{id: id, cpu: cpu, rssKiB: uint32(min(p.RSS/1024, math.MaxUint32)), thrSt: packThreads(p.Threads, p.State),
			read: f32(p.DiskRead), write: f32(p.DiskWrite)})
	}
	slices.SortFunc(st.rows, func(a, b row) int { return int(a.id) - int(b.id) })

	var evs []Event
	if hadPrev {
		cur := make(map[uint32]bool, len(st.rows))
		for _, r := range st.rows {
			cur[r.id] = true
		}
		old := make(map[uint32]bool, len(prev.rows))
		for _, r := range prev.rows {
			old[r.id] = true
			if !cur[r.id] {
				evs = append(evs, Event{At: snap.At, Kind: Exited, Key: h.info[r.id].key, Name: h.info[r.id].name})
			}
		}
		for _, r := range st.rows {
			if !old[r.id] {
				evs = append(evs, Event{At: snap.At, Kind: Started, Key: h.info[r.id].key, Name: h.info[r.id].name})
			}
		}
		for _, e := range evs {
			h.events.push(e)
		}
	}
	if _, evicted := h.snaps.push(st); evicted {
		h.forgetBefore(h.snaps.at(0).at)
	}
	return evs
}

// forgetBefore drops process details that no stored snapshot refers to any more.
func (h *history) forgetBefore(t time.Time) {
	for id, in := range h.info {
		if in.lastSeen.Before(t) {
			delete(h.ids, in.key)
			delete(h.info, id)
		}
	}
}

// expand rebuilds a full snapshot from its stored form.
func (h *history) expand(st storedSnap) ProcSnapshot {
	out := ProcSnapshot{At: st.at, Gap: st.gap, Procs: make([]ProcSample, 0, len(st.rows))}
	for _, r := range st.rows {
		in := h.info[r.id]
		if in == nil {
			continue
		}
		cpu := metric.Unavailable("warming up")
		if !math.IsNaN(float64(r.cpu)) {
			cpu = metric.Of(float64(r.cpu))
		}
		out.Procs = append(out.Procs, ProcSample{
			Key: in.key, PPID: in.ppid, Name: in.name, User: in.user, UID: in.uid, Cmd: in.cmd,
			Service: in.service, UserService: in.userSvc, Container: in.ctr,
			CPU: cpu, RSS: uint64(r.rssKiB) * 1024, Threads: r.threads(), State: r.state(),
			DiskRead: unf32(r.read, "not recorded"), DiskWrite: unf32(r.write, "not recorded"),
		})
	}
	return out
}

// snapIndexAt returns the index of the last snapshot at or before t, or -1.
func (h *history) snapIndexAt(t time.Time) int {
	n := h.snaps.len()
	i := sort.Search(n, func(i int) bool { return h.snaps.at(i).at.After(t) })
	return i - 1
}

// Point is one value at one moment, for charts.
type Point struct {
	At    time.Time
	Value metric.Value
}

// cpuSeries returns one process's CPU across stored snapshots in [from, to].
func (h *history) cpuSeries(k collector.Key, from, to time.Time) []Point {
	return h.series(k, from, to, func(r row) metric.Value {
		if math.IsNaN(float64(r.cpu)) {
			return metric.Unavailable("warming up")
		}
		return metric.Of(float64(r.cpu))
	})
}

// rssSeries returns one process's memory in bytes over [from, to].
func (h *history) rssSeries(k collector.Key, from, to time.Time) []Point {
	return h.series(k, from, to, func(r row) metric.Value { return metric.Of(float64(r.rssKiB) * 1024) })
}

// series reads one value of one process from every snapshot in [from, to].
func (h *history) series(k collector.Key, from, to time.Time, f func(row) metric.Value) []Point {
	id, ok := h.ids[k]
	if !ok {
		return nil
	}
	var out []Point
	for i := max(0, h.snapIndexAt(from)); i < h.snaps.len(); i++ {
		st := h.snaps.at(i)
		if st.at.Before(from) {
			continue
		}
		if st.at.After(to) {
			break
		}
		j := sort.Search(len(st.rows), func(j int) bool { return st.rows[j].id >= id })
		v := metric.Unavailable("not running")
		if j < len(st.rows) && st.rows[j].id == id {
			v = f(st.rows[j])
		}
		out = append(out, Point{At: st.at, Value: v})
	}
	return out
}

// cpuSeriesMany returns CPU series for many processes, reading each snapshot in [from, to] once.
func (h *history) cpuSeriesMany(keys []collector.Key, from, to time.Time) map[collector.Key][]Point {
	ids := make(map[uint32]collector.Key, len(keys))
	out := make(map[collector.Key][]Point, len(keys))
	for _, k := range keys {
		if id, ok := h.ids[k]; ok {
			ids[id] = k
		}
	}
	start := max(0, h.snapIndexAt(from))
	for i := start; i < h.snaps.len(); i++ {
		st := h.snaps.at(i)
		if st.at.Before(from) {
			continue
		}
		if st.at.After(to) {
			break
		}
		seen := make(map[uint32]bool, len(ids))
		for _, r := range st.rows {
			k, ok := ids[r.id]
			if !ok {
				continue
			}
			seen[r.id] = true
			v := metric.Unavailable("warming up")
			if !math.IsNaN(float64(r.cpu)) {
				v = metric.Of(float64(r.cpu))
			}
			out[k] = append(out[k], Point{At: st.at, Value: v})
		}
		for id, k := range ids {
			if !seen[id] {
				out[k] = append(out[k], Point{At: st.at, Value: metric.Unavailable("not running")})
			}
		}
	}
	return out
}
