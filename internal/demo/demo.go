// Package demo is a made-up laptop for procstream --demo, screenshots and golden tests:
// a quiet session with one backup, then a cargo build. Nothing here reads or touches the real machine.
package demo

import (
	"context"
	"math/rand/v2"
	"strconv"
	"sync"
	"time"

	"github.com/knnedy/procstream/internal/collector"
	"github.com/knnedy/procstream/internal/engine"
	"github.com/knnedy/procstream/internal/metric"
)

// Recorded is how much history Prefill makes; the build starts near its end.
const Recorded = 720 * time.Second

const (
	cores                = 4
	buildStart, buildEnd = 640, 1000 // seconds into the session
	copyStart, copyEnd   = 200, 245  // a backup keeps the disk busy
	mib, gib             = float64(1 << 20), float64(1 << 30)
)

type proc struct {
	pid, ppid  int32
	name, user string
	uid        int32
	rssMiB     float64
	threads    int32
	idle, busy float64 // CPU % in the quiet and the build phase
	born, dies int     // seconds into the session; -1 for always
	cmd        string
}

// Laptop is the made-up machine; it implements collector.Collector.
type Laptop struct {
	mu                 sync.Mutex
	t0                 time.Time // the session's first second
	virt               time.Time // the clock while prefilling
	live               bool
	liveAt, liveFrom   time.Time // real and session time when it went live
	rnd                *rand.Rand
	procs              []proc
	core               []collector.CPUTimes
	rx, tx, rd, wr     float64
	lastSys, lastProcs time.Time
	cpuT, read, wrote  map[int32]float64
	killed             map[int32]bool
}

var _ collector.Collector = (*Laptop)(nil)

// New makes the laptop with its session starting at t0. The same t0 gives the same history.
func New(t0 time.Time) *Laptop {
	l := &Laptop{t0: t0, virt: t0, rnd: rand.New(rand.NewPCG(7, 7)), core: make([]collector.CPUTimes, cores),
		rx: 9e9, tx: 2e9, rd: 4e10, wr: 1e10,
		cpuT: map[int32]float64{}, read: map[int32]float64{}, wrote: map[int32]float64{}, killed: map[int32]bool{}}
	l.procs = []proc{
		{1, 0, "systemd", "root", 0, 14, 1, 0, 0, -1, -1, "/sbin/init splash"},
		{305, 1, "systemd-resolved", "systemd", 990, 5.4, 1, 0.1, 0.1, -1, -1, "/usr/lib/systemd/systemd-resolved"},
		{1102, 1, "NetworkManager", "root", 0, 21, 4, 0.2, 0.2, -1, -1, "/usr/sbin/NetworkManager --no-daemon"},
		{1571, 1, "containerd", "root", 0, 17, 14, 0.5, 0.5, -1, -1, "/usr/bin/containerd"},
		{2210, 3749, "pipewire", "dev", 1000, 18, 3, 0.8, 0.8, -1, -1, "/usr/bin/pipewire"},
		{2886, 1, "power-profiles-daemon", "root", 0, 7.6, 4, 0, 0, -1, -1, "/usr/libexec/power-profiles-daemon"},
		{2965, 1, "fwupd", "root", 0, 34, 5, 0, 0, -1, -1, "/usr/libexec/fwupd/fwupd"},
		{2981, 3749, "Xwayland", "dev", 1000, 74, 9, 1.6, 1.6, -1, -1, "/usr/bin/Xwayland :0 -rootless"},
		{3749, 1, "gnome-shell", "dev", 1000, 132, 19, 2.5, 3.0, -1, -1, "/usr/bin/gnome-shell"},
		{396165, 3749, "ptyxis", "dev", 1000, 128, 11, 1.0, 1.2, -1, -1, "/usr/bin/ptyxis --gapplication-service"},
		{41790, 396165, "cargo", "dev", 1000, 88, 12, 0, 41.2, buildStart, buildEnd, "cargo build --release"},
		{41801, 41790, "rustc", "dev", 1000, 1400, 1, 95, 95, buildStart - 30, buildStart + 3, "rustc --crate-name serde --edition 2021"},
		{41822, 41790, "rustc", "dev", 1000, 612, 1, 0, 98.0, buildStart + 2, buildEnd, "rustc --crate-name procstream --edition 2024"},
		{41827, 41790, "rustc", "dev", 1000, 540, 1, 0, 97.1, buildStart + 4, buildEnd - 20, "rustc --crate-name tokio --edition 2021"},
		{41830, 41790, "rustc", "dev", 1000, 498, 1, 0, 93.6, buildStart + 6, buildEnd - 40, "rustc --crate-name regex --edition 2021"},
		{41835, 41790, "build-script-build", "dev", 1000, 24, 2, 0, 22.4, buildStart + 8, buildEnd - 60, "target/release/build/ring/build-script-build"},
		{41841, 41835, "cc", "dev", 1000, 31, 1, 0, 14.8, buildStart + 10, buildEnd - 60, "cc -O3 -c crypto/fipsmodule/bcm.c"},
		{41843, 41790, "ld", "dev", 1000, 190, 1, 0, 4.3, buildStart + 12, buildEnd, "ld -o target/release/deps/libring.so"},
		{30001, 3749, "chrome", "dev", 1000, 1400, 30, 6, 6, -1, buildStart - 2, "/opt/google/chrome/chrome --type=renderer"},
		{38112, 3749, "rsync", "dev", 1000, 46, 1, 14, 14, copyStart, copyEnd, "rsync -a /home/dev/ /media/dev/backup/"},
	}
	ffRSS, ffThr := []float64{610, 240, 180, 120, 90, 70, 50, 30, 20}, []int32{80, 20, 12, 10, 8, 6, 5, 4, 3}
	for i := range 9 {
		p := proc{int32(5100 + i), 5100, "firefox", "dev", 1000, ffRSS[i], ffThr[i], 0.3, 0.4, -1, -1, "/usr/lib/firefox/firefox -contentproc"}
		if i == 0 {
			p.ppid, p.cmd = 3749, "/usr/lib/firefox/firefox"
		}
		if i < 3 {
			p.idle, p.busy = 1.2, 1.8
		}
		l.procs = append(l.procs, p)
	}
	for i := range 16 {
		p := proc{int32(6200 + i), 6200, "code", "dev", 1000, 20, 205 / 16, 0.4, 0.35, -1, -1, "/usr/share/code/code --type=utility"}
		if i < 4 {
			p.rssMiB = []float64{300, 180, 120, 60}[i]
		}
		if i == 0 {
			p.ppid, p.cmd = 3749, "/usr/share/code/code"
		}
		l.procs = append(l.procs, p)
	}
	for i := range 38 {
		k := "kworker/" + strconv.Itoa(i%4) + ":" + strconv.Itoa(i/4)
		l.procs = append(l.procs, proc{int32(60 + i), 2, k, "root", 0, 0, 1, 0, 0, -1, -1, "[" + k + "]"})
	}
	return l
}

// Prefill samples the first Recorded of the session into eng at once, then the laptop runs
// on in real time. eng must use l.Now as its clock.
func (l *Laptop) Prefill(ctx context.Context, eng *engine.Engine) {
	for s := 0; s < int(Recorded/time.Second); s++ {
		l.mu.Lock()
		l.virt = l.t0.Add(time.Duration(s) * time.Second)
		l.mu.Unlock()
		eng.SampleSystem(ctx)
		if s%2 == 0 {
			eng.SampleProcs(ctx)
		}
	}
	l.mu.Lock()
	l.live, l.liveAt, l.liveFrom = true, time.Now(), l.virt.Add(time.Second)
	l.mu.Unlock()
}

// Now is the session's clock: stepped while prefilling, then real time from there on.
func (l *Laptop) Now() time.Time {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.now()
}

func (l *Laptop) now() time.Time {
	if l.live {
		return l.liveFrom.Add(time.Since(l.liveAt))
	}
	return l.virt
}

// User is who the demo is logged in as, and UID their user ID.
func (l *Laptop) User() string { return "dev" }

func (l *Laptop) UID() int32 { return 1000 }

func (l *Laptop) Static(context.Context) (collector.Static, error) {
	return collector.Static{Hostname: "laptop", OS: "linux", Platform: "Linux 6.17", Kernel: "6.17.0",
		CPUModel: "Laptop CPU", Cores: cores}, nil
}

func (l *Laptop) Cmdline(_ context.Context, pid int32) (string, error) {
	for _, p := range l.procs {
		if p.pid == pid {
			return p.cmd, nil
		}
	}
	return "", collector.ErrExited
}

// build is how far into the build the session is: 0 quiet, 1 flat out, ramping over 6 s.
func build(s float64) float64 {
	return min(1, max(0, (s-buildStart)/6), max(0, (buildEnd+6-s)/6))
}

func (l *Laptop) System(context.Context) (collector.System, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	at := l.now()
	dt := 1.0
	if !l.lastSys.IsZero() {
		dt = max(0, at.Sub(l.lastSys).Seconds())
	}
	l.lastSys = at
	s := at.Sub(l.t0).Seconds()
	up, r := build(s), l.rnd.Float64
	cs := make([]collector.CPUTimes, cores)
	var all collector.CPUTimes
	for c := range cores {
		idle := 0.06 + 0.05*r()
		if r() < 0.06 {
			idle += 0.15
		}
		full := 0.30 + 0.08*r()
		if c < 3 {
			full = 0.97 + 0.03*r()
		}
		burst := 0.0
		if s >= 360 && s < 375 && c < 2 {
			burst = 0.55 // gnome-shell, minute 6
		}
		l.core[c].Busy += (idle + burst + (full-idle)*up) * dt
		l.core[c].Total += dt
		cs[c] = collector.CPUTimes{Busy: l.core[c].Busy + 1000, Total: l.core[c].Total + 5000}
		all.Busy += cs[c].Busy
		all.Total += cs[c].Total
	}
	l.rx += ((40+30*r())*1024 + up*(1.1+0.25*r())*mib) * dt
	l.tx += ((8+6*r())*1024 + up*40*1024) * dt
	l.rd += ((0.2+0.4*r())*mib + up*(18+10*r())*mib) * dt
	l.wr += ((0.1+0.2*r())*mib + up*(2.5+r())*mib) * dt
	if s >= copyStart && s < copyEnd {
		l.rd += 41 * mib * dt
		l.wr += 40 * mib * dt
	}
	used := 5.2*gib + up*0.9*gib
	return collector.System{
		At: at, CPU: all, Cores: cs,
		FreqMHz: metric.Of(1400 + up*1500), CPUTemp: metric.Of(float64(int(55 + 37*up + 0.5))),
		Battery: &collector.Battery{Percent: max(20, float64(int(70-8*s/720+0.5))), State: collector.Discharging,
			Watts: metric.Of(float64(int((6+8*up)*10+0.5)) / 10), Left: metric.Of(7800)},
		MemTotal: metric.Of(11.7 * gib), MemUsed: metric.Of(used), MemAvailable: metric.Of(11.7*gib - used),
		MemCached: metric.Of(1.3 * gib), SwapTotal: metric.Of(4 * gib), SwapUsed: metric.Of(0.43 * 4 * gib),
		Disks:    []collector.Disk{{Mount: "/", Device: "/dev/nvme0n1p2", FSType: "ext4", Total: 512 << 30, Used: 210 << 30}},
		DiskRead: metric.Of(l.rd), DiskWrite: metric.Of(l.wr), NetRx: metric.Of(l.rx), NetTx: metric.Of(l.tx),
		Ifaces: []collector.Iface{{Name: "wlan0", Rx: uint64(l.rx), Tx: uint64(l.tx)}},
		Load:   [3]metric.Value{metric.Of(0.9 + 2.3*up), metric.Of(0.8 + 0.6*up), metric.Of(0.98)},
		Uptime: metric.Of(108000 + s),
	}, nil
}

var services = map[string]string{"systemd-resolved": "systemd-resolved", "NetworkManager": "NetworkManager",
	"containerd": "containerd", "power-profiles-daemon": "power-profiles-daemon", "fwupd": "fwupd"}

func (l *Laptop) alive(p proc, s float64) bool {
	return !l.killed[p.pid] && (p.born < 0 || s >= float64(p.born)) && (p.dies < 0 || s < float64(p.dies))
}

func (l *Laptop) Processes(context.Context) ([]collector.Proc, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	at := l.now()
	dt := 2.0
	if !l.lastProcs.IsZero() {
		dt = max(0, at.Sub(l.lastProcs).Seconds())
	}
	l.lastProcs = at
	s := at.Sub(l.t0).Seconds()
	up, busy, r := build(s), build(s) > 0, l.rnd.Float64
	boot := l.t0.Add(-108000 * time.Second)
	out := []collector.Proc{}
	for _, p := range l.procs {
		if !l.alive(p, s) {
			continue
		}
		r := r
		if p.name == "rsync" { // steady, so it never shifts the others' made-up numbers
			r = func() float64 { return 0.5 }
		}
		pct := p.idle + (p.busy-p.idle)*up
		if p.pid == 3749 && s >= 360 && s < 375 {
			pct = 110 // the gnome-shell burst
		}
		ran := dt
		if p.born >= 0 {
			ran = min(dt, s-float64(p.born))
		}
		l.cpuT[p.pid] += pct * (0.85 + 0.3*r()) / 100 * max(0, ran)
		start := boot.Add(time.Duration(p.pid%600) * time.Second)
		if p.born >= 0 {
			start = l.t0.Add(time.Duration(p.born) * time.Second)
		}
		grow := 1.0
		if p.born >= 0 && p.name == "rustc" {
			grow += 0.05 * (s - float64(p.born)) / 80
		}
		if p.pid == 5100 { // firefox's main process leaks: about +900 MiB in 10 min, up to 20 min
			grow = 1 + min(s, 1200)*1.5/p.rssMiB
		}
		state := collector.StateSleeping
		if pct > 20 {
			state = collector.StateRunning
		}
		pr := collector.Proc{PID: p.pid, PPID: p.ppid, Name: p.name, UID: p.uid, User: p.user,
			Start: start.UnixMilli(), CPUTime: l.cpuT[p.pid], State: state,
			RSS: uint64(p.rssMiB * mib * grow), Threads: p.threads, Service: services[p.name]}
		if p.name == "pipewire" {
			pr.Service, pr.UserService = "pipewire", true
		}
		if p.user != l.User() {
			na := metric.Unavailable("needs root (another user's)")
			pr.DiskRead, pr.DiskWrite = na, na
		} else {
			w := map[string]float64{"firefox": 0.3, "code": 0.1, "rsync": 38}[p.name]
			if p.name == "rsync" {
				l.read[p.pid] += 39 * mib * dt
			}
			if busy {
				w += map[string]float64{"rustc": 6, "ld": 9, "cargo": 1.5, "build-script-build": 0.5}[p.name] * up
				if p.name == "rustc" || p.name == "ld" {
					l.read[p.pid] += 0.2 * mib * dt
				}
			}
			l.wrote[p.pid] += w * mib * dt * (0.8 + 0.4*r())
			pr.DiskRead, pr.DiskWrite = metric.Of(l.read[p.pid]), metric.Of(l.wrote[p.pid])
		}
		out = append(out, pr)
	}
	return out, nil
}

// Kill makes the demo processes go away, as if they had exited; no real process is touched.
func (l *Laptop) Kill(keys []collector.Key) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, k := range keys {
		l.killed[k.PID] = true
	}
}

func (l *Laptop) find(pid int32) (proc, bool) {
	for _, p := range l.procs {
		if p.pid == pid {
			return p, true
		}
	}
	return proc{}, false
}

// Inspect makes up what a demo process has open.
func (l *Laptop) Inspect(_ context.Context, k collector.Key) collector.Inspection {
	p, ok := l.find(k.PID)
	if !ok {
		return collector.Inspection{SocketsErr: collector.ErrExited, FilesErr: collector.ErrExited}
	}
	if p.user != l.User() {
		return collector.Inspection{SocketsErr: collector.ErrNeedsRoot, FilesErr: collector.ErrNeedsRoot, Pipes: -1, Other: -1}
	}
	in := collector.Inspection{Pipes: 2, Other: 6,
		Files: []collector.OpenFile{{FD: 3, Path: "/home/dev/.cache/" + p.name + "/state"}}}
	switch {
	case p.pid == 6200: // code serves the project's dev server
		in.Sockets = []collector.Socket{{Proto: "tcp", Local: "127.0.0.1:3000", Port: 3000, State: "LISTEN"}}
		in.Files = append(in.Files, collector.OpenFile{FD: 21, Path: "/home/dev/src/app/main.go"})
	case p.pid == 5100:
		in.Sockets = []collector.Socket{
			{Proto: "tcp", Local: "10.0.0.2:51544", Remote: "140.82.112.4:443", Port: 51544, State: "ESTABLISHED"},
			{Proto: "tcp", Local: "10.0.0.2:51560", Remote: "151.101.1.140:443", Port: 51560, State: "ESTABLISHED"},
		}
		in.Files = append(in.Files, collector.OpenFile{FD: 44, Path: "/home/dev/.mozilla/firefox/dev.default/places.sqlite"})
	case p.name == "cargo" || p.name == "rustc" || p.name == "ld":
		in.Files = append(in.Files, collector.OpenFile{FD: 7, Path: "/home/dev/src/app/target/release/.cargo-lock"})
	}
	return in
}

// PortOwners answers the palette's port lookup from the demo's own sockets.
func (l *Laptop) PortOwners(_ context.Context, port uint32) ([]int32, bool, error) {
	if port == 3000 {
		return []int32{6200}, false, nil
	}
	return nil, false, nil
}
