//go:build linux

package collector

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"

	"github.com/knnedy/procstream/internal/metric"
)

// clockTicks is USER_HZ; it is 100 on every mainstream Linux build (and gopsutil assumes the same).
const clockTicks = 100

type procCache struct {
	mu     sync.Mutex
	bootMs int64
	meta   map[Key]procMeta // per process: fields that never change
	page   uint64
	uid    uint32 // ours: only our own processes' io is readable
	root   bool
	buf    []byte // one read buffer for every /proc file a scan reads
}

type procMeta struct {
	name    string
	uid     int32
	service string
	userSvc bool
	ctr     string
	wRaw    float64 // last write_bytes and cancelled_write_bytes read
	cRaw    float64
	wNet    float64 // writes that were not cancelled: only grows
	ioSeen  bool
}

// netWrites keeps a write counter without bytes the kernel counted, then dropped before
// they reached the disk (a temp file deleted or truncated); it never runs backwards.
func (m *procMeta) netWrites(w, cancelled float64) float64 {
	if !m.ioSeen {
		m.wNet, m.ioSeen = max(0, w-cancelled), true
	} else if d := (w - m.wRaw) - (cancelled - m.cRaw); d > 0 {
		m.wNet += d
	}
	m.wRaw, m.cRaw = w, cancelled
	return m.wNet
}

var linuxProcs = &procCache{meta: map[Key]procMeta{}, page: uint64(os.Getpagesize())}

func (g *Gopsutil) Processes(ctx context.Context) ([]Proc, error) {
	c := linuxProcs
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.bootMs == 0 {
		c.uid, c.root = uint32(os.Getuid()), os.Geteuid() == 0
		b, err := bootTimeMs()
		if err != nil {
			return nil, err
		}
		c.bootMs = b
	}
	ents, err := os.ReadDir("/proc")
	if err != nil {
		return nil, err
	}
	out := make([]Proc, 0, len(ents))
	live := make(map[Key]bool, len(ents))
	for _, e := range ents {
		pid, err := strconv.ParseInt(e.Name(), 10, 32)
		if err != nil {
			continue
		}
		c.buf, err = readInto("/proc/"+e.Name()+"/stat", c.buf)
		if err != nil {
			continue // exited between ReadDir and now
		}
		st, err := parseStat(c.buf)
		if err != nil {
			continue
		}
		p := Proc{
			PID:     int32(pid),
			PPID:    st.ppid,
			Start:   c.bootMs + st.startTicks*1000/clockTicks,
			CPUTime: float64(st.utime+st.stime) / clockTicks,
			RSS:     st.rssPages * c.page,
			Threads: st.threads,
			State:   linuxState(st.state),
			UID:     -1,
		}
		k := p.Key()
		live[k] = true
		m, ok := c.meta[k]
		if !ok {
			m = procMeta{name: st.comm, uid: -1}
			if len(st.comm) == 15 { // kernel truncates comm; take the full name from argv[0]
				if full := argv0("/proc/" + e.Name() + "/cmdline"); full != "" {
					m.name = full
				}
			}
			if fi, err := os.Stat("/proc/" + e.Name()); err == nil {
				if sys, ok := fi.Sys().(*syscall.Stat_t); ok {
					m.uid = int32(sys.Uid)
				}
			}
			m.service, m.userSvc, m.ctr = placement(e.Name()) // a cgroup rarely changes: read once
			c.meta[k] = m
		}
		p.Name, p.UID = m.name, m.uid
		p.Service, p.UserService, p.Container = m.service, m.userSvc, m.ctr
		if m.uid >= 0 {
			p.User = g.users.name(m.uid)
		}
		p.DiskRead, p.DiskWrite = noIO, noIO
		if c.root || (m.uid >= 0 && uint32(m.uid) == c.uid) { // others' io is unreadable: never try
			var r, w, cw float64
			var ok bool
			if c.buf, err = readInto("/proc/"+e.Name()+"/io", c.buf); err == nil {
				r, w, cw, ok = parseIO(c.buf)
			}
			if ok {
				p.DiskRead, p.DiskWrite = metric.Of(r), metric.Of(m.netWrites(w, cw))
				c.meta[k] = m
			} else {
				p.DiskRead, p.DiskWrite = ioDenied, ioDenied // setuid programs refuse even their owner
			}
		}
		out = append(out, p)
	}
	for k := range c.meta { // forget processes that exited
		if !live[k] {
			delete(c.meta, k)
		}
	}
	return out, nil
}

func (g *Gopsutil) Cmdline(_ context.Context, pid int32) (string, error) {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(int(pid)) + "/cmdline")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(bytes.ReplaceAll(bytes.TrimRight(b, "\x00"), []byte{0}, []byte{' '}))), nil
}

type statFields struct {
	comm       string
	state      byte
	ppid       int32
	utime      uint64
	stime      uint64
	threads    int32
	startTicks int64
	rssPages   uint64
}

// parseStat reads /proc/<pid>/stat. comm may contain spaces and parentheses, so it is
// bounded by the first '(' and the last ')'.
func parseStat(b []byte) (statFields, error) {
	var s statFields
	open := bytes.IndexByte(b, '(')
	closeIdx := bytes.LastIndexByte(b, ')')
	if open < 0 || closeIdx < open {
		return s, errors.New("bad stat")
	}
	s.comm = string(b[open+1 : closeIdx])
	f := strings.Fields(string(b[closeIdx+1:]))
	// f[0] is field 3 (state); field n is f[n-3].
	if len(f) < 22 {
		return s, errors.New("short stat")
	}
	s.state = f[0][0]
	num := func(n int) uint64 { v, _ := strconv.ParseUint(f[n-3], 10, 64); return v }
	s.ppid = int32(num(4))
	s.utime = num(14)
	s.stime = num(15)
	s.threads = int32(num(20))
	s.startTicks = int64(num(22))
	s.rssPages = num(24)
	return s, nil
}

// linuxState maps the state letter in /proc/<pid>/stat.
func linuxState(c byte) State {
	switch c {
	case 'R':
		return StateRunning
	case 'S':
		return StateSleeping
	case 'D':
		return StateDiskWait
	case 'T', 't':
		return StateStopped
	case 'Z':
		return StateZombie
	case 'I':
		return StateIdle
	}
	return StateUnknown
}

func argv0(path string) string {
	b, err := os.ReadFile(path)
	if err != nil || len(b) == 0 {
		return ""
	}
	if i := bytes.IndexByte(b, 0); i >= 0 {
		b = b[:i]
	}
	return filepath.Base(string(b))
}

func bootTimeMs() (int64, error) {
	b, err := os.ReadFile("/proc/stat")
	if err != nil {
		return 0, err
	}
	for _, line := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(line, "btime "); ok {
			sec, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
			return sec * 1000, err
		}
	}
	return 0, errors.New("no btime in /proc/stat")
}

// Identify returns a live process's start time (ms since epoch, as in Proc.Start).
// A zombie has exited, so it reports ErrExited.
func Identify(pid int32) (int64, error) {
	if pid <= 0 {
		return 0, ErrExited
	}
	b, err := os.ReadFile("/proc/" + strconv.Itoa(int(pid)) + "/stat")
	if err != nil {
		return 0, ErrExited
	}
	st, err := parseStat(b)
	if err != nil {
		return 0, err
	}
	if st.state == 'Z' || st.state == 'X' {
		return 0, ErrExited
	}
	c := linuxProcs
	c.mu.Lock()
	if c.bootMs == 0 {
		if c.bootMs, err = bootTimeMs(); err != nil {
			c.mu.Unlock()
			return 0, err
		}
	}
	boot := c.bootMs
	c.mu.Unlock()
	return boot + st.startTicks*1000/clockTicks, nil
}

// noIO is why another user's disk I/O is missing.
var noIO = metric.Unavailable("needs root (another user's)")

var ioDenied = metric.Unavailable("not readable")

// readIO reads storage bytes (read_bytes, write_bytes, cancelled_write_bytes) from /proc/PID/io.
func readIO(path string) (r, w, cancelled float64, ok bool) {
	b, err := readInto(path, nil)
	if err != nil {
		return 0, 0, 0, false
	}
	return parseIO(b)
}

// parseIO picks the three storage counters out of /proc/PID/io without copying the file.
func parseIO(b []byte) (r, w, cancelled float64, ok bool) {
	found := 0
	for len(b) > 0 {
		line := b
		if i := bytes.IndexByte(b, '\n'); i >= 0 {
			line, b = b[:i], b[i+1:]
		} else {
			b = nil
		}
		k, v, ok := bytes.Cut(line, []byte(": "))
		if !ok {
			continue
		}
		var dst *float64
		switch string(k) { // no allocation: the compiler compares in place
		case "read_bytes":
			dst, found = &r, found+1
		case "write_bytes":
			dst, found = &w, found+1
		case "cancelled_write_bytes":
			dst = &cancelled
		default:
			continue
		}
		n, err := strconv.ParseUint(string(v), 10, 64)
		if err != nil {
			return 0, 0, 0, false
		}
		*dst = float64(n)
	}
	return r, w, cancelled, found == 2
}
