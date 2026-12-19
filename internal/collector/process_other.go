//go:build !linux

package collector

import (
	"context"
	"slices"
	"sync"

	"github.com/shirou/gopsutil/v4/process"
)

// otherProcs keeps gopsutil handles between ticks so slow fields (start time, user) are read once.
var otherProcs = struct {
	sync.Mutex
	handles map[int32]*procHandle
}{handles: map[int32]*procHandle{}}

type procHandle struct {
	p     *process.Process
	name  string
	ppid  int32
	start int64
	uid   int32
	user  string
}

func (g *Gopsutil) Processes(ctx context.Context) ([]Proc, error) {
	pids, err := process.PidsWithContext(ctx)
	if err != nil {
		return nil, err
	}
	otherProcs.Lock()
	defer otherProcs.Unlock()
	threads := threadCounts()
	live := make(map[int32]bool, len(pids))
	out := make([]Proc, 0, len(pids))
	for _, pid := range pids {
		h, ok := otherProcs.handles[pid]
		if !ok {
			p, err := process.NewProcessWithContext(ctx, pid)
			if err != nil {
				continue
			}
			h = &procHandle{p: p, uid: -1}
			h.name, _ = p.NameWithContext(ctx)
			h.ppid, _ = p.PpidWithContext(ctx)
			h.start, _ = p.CreateTimeWithContext(ctx)
			if uids, err := p.UidsWithContext(ctx); err == nil && len(uids) > 0 {
				h.uid = int32(uids[0])
			}
			h.user, _ = p.UsernameWithContext(ctx) // Windows: owner via the process token
			otherProcs.handles[pid] = h
		}
		live[pid] = true
		pr := Proc{PID: pid, PPID: h.ppid, Name: h.name, UID: h.uid, User: h.user, Start: h.start}
		if t, err := h.p.TimesWithContext(ctx); err == nil {
			pr.CPUTime = t.User + t.System
		}
		if m, err := h.p.MemoryInfoWithContext(ctx); err == nil {
			pr.RSS = m.RSS
		}
		if n, ok := threads[pid]; ok {
			pr.Threads = n
		} else if n, err := h.p.NumThreadsWithContext(ctx); err == nil {
			pr.Threads = n
		}
		pr.DiskRead, pr.DiskWrite = procIO(ctx, h.p)
		out = append(out, pr)
	}
	for pid := range otherProcs.handles {
		if !live[pid] {
			delete(otherProcs.handles, pid)
		}
	}
	return out, nil
}

func (g *Gopsutil) Cmdline(ctx context.Context, pid int32) (string, error) {
	p, err := process.NewProcessWithContext(ctx, pid)
	if err != nil {
		return "", err
	}
	return p.CmdlineWithContext(ctx)
}

// Identify returns a live process's start time (ms since epoch, as in Proc.Start).
// A zombie has exited, so it reports ErrExited.
func Identify(pid int32) (int64, error) {
	if pid <= 0 {
		return 0, ErrExited
	}
	p, err := process.NewProcess(pid)
	if err != nil {
		return 0, ErrExited
	}
	if st, err := p.Status(); err == nil && slices.Contains(st, process.Zombie) {
		return 0, ErrExited
	}
	return p.CreateTime()
}
