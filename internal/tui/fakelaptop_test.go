package tui

import (
	"math/rand/v2"
	"strconv"
	"time"

	"github.com/knnedy/procstream/internal/collector"
	"github.com/knnedy/procstream/internal/metric"
)

// fakeProc is one made-up process: cpu is % in the idle and the busy phase; born and dies are
// seconds into the recording, -1 for always.
type fakeProc struct {
	pid, ppid  int32
	name, user string
	uid        int32
	rssMiB     float64
	threads    int32
	idle, busy float64
	born, dies int
	cmd        string
}

// fakeLaptop is 12 made-up minutes of dev@laptop: quiet, then a cargo build from minute 10.7,
// a chrome renderer exiting just before it, a gnome-shell burst at minute 6 and a firefox leak.
// The same every run (seeded), so goldens and README shots hold no real data.
func fakeLaptop() recording {
	const n, cores, ramp = 720, 4, 640
	const mib, gib = float64(1 << 20), float64(1 << 30)
	t0 := time.Date(2026, 12, 19, 14, 15, 33, 0, time.UTC)
	boot := t0.Add(-108000 * time.Second)
	rnd := rand.New(rand.NewPCG(7, 7))
	ps := []fakeProc{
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
		{41790, 396165, "cargo", "dev", 1000, 88, 12, 0, 41.2, ramp, -1, "cargo build --release"},
		{41801, 41790, "rustc", "dev", 1000, 1400, 1, 0, 95, ramp - 30, ramp + 3, "rustc --crate-name serde --edition 2021"},
		{41822, 41790, "rustc", "dev", 1000, 612, 1, 0, 98.0, ramp + 2, -1, "rustc --crate-name procstream --edition 2024"},
		{41827, 41790, "rustc", "dev", 1000, 540, 1, 0, 97.1, ramp + 4, -1, "rustc --crate-name tokio --edition 2021"},
		{41830, 41790, "rustc", "dev", 1000, 498, 1, 0, 93.6, ramp + 6, -1, "rustc --crate-name regex --edition 2021"},
		{41835, 41790, "build-script-build", "dev", 1000, 24, 2, 0, 22.4, ramp + 8, -1, "target/release/build/ring/build-script-build"},
		{41841, 41835, "cc", "dev", 1000, 31, 1, 0, 14.8, ramp + 10, -1, "cc -O3 -c crypto/fipsmodule/bcm.c"},
		{41843, 41790, "ld", "dev", 1000, 190, 1, 0, 4.3, ramp + 12, -1, "ld -o target/release/deps/libring.so"},
		{30001, 3749, "chrome", "dev", 1000, 1400, 30, 6, 0, -1, ramp - 2, "/opt/google/chrome/chrome --type=renderer"},
	}
	ffRSS, ffThr := []float64{610, 240, 180, 120, 90, 70, 50, 30, 20}, []int32{80, 20, 12, 10, 8, 6, 5, 4, 3}
	for i := range 9 {
		p := fakeProc{int32(5100 + i), 5100, "firefox", "dev", 1000, ffRSS[i], ffThr[i], 0.3, 0.4, -1, -1, "/usr/lib/firefox/firefox -contentproc"}
		if i == 0 {
			p.ppid, p.cmd = 3749, "/usr/lib/firefox/firefox"
		}
		if i < 3 {
			p.idle, p.busy = 1.2, 1.8
		}
		ps = append(ps, p)
	}
	for i := range 16 {
		p := fakeProc{int32(6200 + i), 6200, "code", "dev", 1000, 20, 205 / 16, 0.4, 0.35, -1, -1, "/usr/share/code/code --type=utility"}
		if i < 4 {
			p.rssMiB = []float64{300, 180, 120, 60}[i]
		}
		if i == 0 {
			p.ppid, p.cmd = 3749, "/usr/share/code/code"
		}
		ps = append(ps, p)
	}
	for i := range 38 {
		k := "kworker/" + strconv.Itoa(i%4) + ":" + strconv.Itoa(i/4)
		ps = append(ps, fakeProc{int32(60 + i), 2, k, "root", 0, 0, 1, 0, 0, -1, -1, "[" + k + "]"})
	}
	services := map[string]string{"systemd-resolved": "systemd-resolved", "NetworkManager": "NetworkManager",
		"containerd": "containerd", "power-profiles-daemon": "power-profiles-daemon", "fwupd": "fwupd"}
	ioW := map[string]float64{"rustc": 6, "ld": 9, "cargo": 1.5, "build-script-build": 0.5}
	ioIdle := map[string]float64{"firefox": 0.3, "code": 0.1}
	alive := func(p fakeProc, s int) bool { return (p.born < 0 || s >= p.born) && (p.dies < 0 || s < p.dies) }

	cpuT, wrote, read := map[int32]float64{}, map[int32]float64{}, map[int32]float64{}
	core := make([]collector.CPUTimes, cores)
	rx, tx, rd, wr := 9e9, 2e9, 4e10, 1e10
	rec := recording{Static: collector.Static{Hostname: "laptop", OS: "linux", Platform: "Linux 6.17", Kernel: "6.17.0",
		CPUModel: "Laptop CPU", Cores: cores}, Cmdlines: map[int32]string{}}
	for _, p := range ps {
		rec.Cmdlines[p.pid] = p.cmd
	}
	for s := range n {
		busy := s >= ramp
		up := min(1, max(0, float64(s-ramp)/6))
		var load [cores]float64
		for c := range cores {
			idle := 0.06 + 0.05*rnd.Float64()
			if rnd.Float64() < 0.06 {
				idle += 0.15
			}
			full := 0.30 + 0.08*rnd.Float64()
			if c < 3 {
				full = 0.97 + 0.03*rnd.Float64()
			}
			burst := 0.0
			if s >= 360 && s < 375 && c < 2 {
				burst = 0.55 // gnome-shell, minute 6
			}
			load[c] = idle + burst + (full-idle)*up
		}
		var all collector.CPUTimes
		for c := range cores {
			core[c].Busy += load[c]
			core[c].Total++
			all.Busy += core[c].Busy
			all.Total += core[c].Total
		}
		all.Busy += 5000
		all.Total += 20000
		rx += (40+30*rnd.Float64())*1024 + up*(1.1+0.25*rnd.Float64())*mib
		tx += (8+6*rnd.Float64())*1024 + up*40*1024
		rd += (0.2+0.4*rnd.Float64())*mib + up*(18+10*rnd.Float64())*mib
		wr += (0.1+0.2*rnd.Float64())*mib + up*(2.5+rnd.Float64())*mib
		used := 5.2*gib + up*0.9*gib
		cs := make([]collector.CPUTimes, cores)
		for c := range cores {
			cs[c] = collector.CPUTimes{Busy: core[c].Busy + 1000, Total: core[c].Total + 5000}
		}
		sys := collector.System{
			At: t0.Add(time.Duration(s) * time.Second), CPU: all, Cores: cs,
			FreqMHz: metric.Of(1400 + up*1500), CPUTemp: metric.Of(float64(int(55 + 37*up + 0.5))),
			Battery: &collector.Battery{Percent: float64(int(70 - 8*float64(s)/720 + 0.5)), State: collector.Discharging,
				Watts: metric.Of(float64(int((6+8*up)*10+0.5)) / 10), Left: metric.Of(7800)},
			MemTotal: metric.Of(11.7 * gib), MemUsed: metric.Of(used), MemAvailable: metric.Of(11.7*gib - used),
			MemCached: metric.Of(1.3 * gib), SwapTotal: metric.Of(4 * gib), SwapUsed: metric.Of(0.43 * 4 * gib),
			Disks:    []collector.Disk{{Mount: "/", Device: "/dev/nvme0n1p2", FSType: "ext4", Total: 512 << 30, Used: 210 << 30}},
			DiskRead: metric.Of(rd), DiskWrite: metric.Of(wr), NetRx: metric.Of(rx), NetTx: metric.Of(tx),
			Ifaces: []collector.Iface{{Name: "wlan0", Rx: uint64(rx), Tx: uint64(tx)}},
			Load:   [3]metric.Value{metric.Of(0.9 + 2.3*up), metric.Of(0.8 + 0.6*up), metric.Of(0.98)},
			Uptime: metric.Of(float64(108000 + s)),
		}
		fr := collector.Frame{System: sys}
		if s%2 == 0 {
			procs := []collector.Proc{}
			for _, p := range ps {
				if !alive(p, s) {
					continue
				}
				pct := p.idle
				if busy || p.pid == 41801 {
					pct = p.busy
				}
				if pct > 0 {
					pct *= 0.85 + 0.3*rnd.Float64()
				}
				start := boot.Add(time.Duration(p.pid%600) * time.Second)
				if p.born >= 0 {
					start = t0.Add(time.Duration(p.born) * time.Second)
				}
				grow := 1.0
				if p.born >= 0 && p.name == "rustc" {
					grow += 0.05 * float64(s-p.born) / 80
				}
				if p.pid == 5100 { // firefox's main process leaks: about +900 MiB in 10 min
					grow = 1 + float64(s)*1.5/p.rssMiB
				}
				state := collector.StateSleeping
				if pct > 20 {
					state = collector.StateRunning
				}
				pr := collector.Proc{PID: p.pid, PPID: p.ppid, Name: p.name, UID: p.uid, User: p.user,
					Start: start.UnixMilli(), CPUTime: float64(int(cpuT[p.pid]*1000+0.5)) / 1000, State: state,
					RSS: uint64(p.rssMiB * mib * grow), Threads: p.threads, Service: services[p.name]}
				if p.name == "pipewire" {
					pr.Service, pr.UserService = "pipewire", true
				}
				if p.user != "dev" {
					na := metric.Unavailable("needs root (another user's)")
					pr.DiskRead, pr.DiskWrite = na, na
				} else {
					w := ioIdle[p.name]
					if busy {
						w += ioW[p.name]
					}
					wrote[p.pid] += w * mib * 2 * (0.8 + 0.4*rnd.Float64())
					if busy && (p.name == "rustc" || p.name == "ld") {
						read[p.pid] += 0.2 * mib * 2
					}
					pr.DiskRead, pr.DiskWrite = metric.Of(read[p.pid]), metric.Of(wrote[p.pid])
				}
				procs = append(procs, pr)
			}
			fr.Procs = procs
			for _, p := range ps { // CPU used during the next 2 s, so a process is born with none
				if !alive(p, s) {
					continue
				}
				pct := p.idle
				if busy || p.pid == 41801 {
					pct = p.busy
				}
				if p.pid == 3749 && s >= 360 && s < 375 {
					pct = 110
				}
				cpuT[p.pid] += pct * (0.85 + 0.3*rnd.Float64()) / 100 * 2
			}
		}
		rec.Frames = append(rec.Frames, fr)
	}
	return rec
}

func itoa(i int) string { return string(rune('0' + i/10%10))[:min(1, i/10)] + string(rune('0'+i%10)) }
