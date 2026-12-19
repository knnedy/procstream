package collector

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/knnedy/procstream/internal/metric"
	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/load"
	"github.com/shirou/gopsutil/v4/mem"
	"github.com/shirou/gopsutil/v4/net"
)

// partitionsTTL bounds how often mounts are listed; listing is slow, statfs is cheap.
const partitionsTTL = 60 * time.Second

// Gopsutil reads counters through gopsutil, with faster native paths where they matter.
type Gopsutil struct {
	mu        sync.Mutex
	parts     []disk.PartitionStat
	partsAt   time.Time
	freqPaths []string
	freqOnce  sync.Once
	users     userCache
	temps     tempCache
	battery   batteryCache
}

// NewGopsutil returns a collector for the current OS.
func NewGopsutil() *Gopsutil { return &Gopsutil{} }

func (g *Gopsutil) Static(ctx context.Context) (Static, error) {
	s := Static{OS: runtime.GOOS}
	if h, err := host.InfoWithContext(ctx); err == nil {
		s.Hostname = h.Hostname
		s.Platform = strings.TrimSpace(h.Platform + " " + h.PlatformVersion)
		s.Kernel = h.KernelVersion
	}
	if infos, err := cpu.InfoWithContext(ctx); err == nil && len(infos) > 0 {
		s.CPUModel = infos[0].ModelName
	}
	if n, err := cpu.CountsWithContext(ctx, true); err == nil {
		s.Cores = n
	}
	return s, nil
}

func (g *Gopsutil) System(ctx context.Context) (System, error) {
	s := System{At: time.Now()}

	if t, err := cpu.TimesWithContext(ctx, false); err == nil && len(t) > 0 {
		s.CPU = cpuTimes(t[0])
	} else {
		return s, err // without CPU totals the sample is useless
	}
	if per, err := cpu.TimesWithContext(ctx, true); err == nil {
		for _, t := range per {
			s.Cores = append(s.Cores, cpuTimes(t))
		}
	}
	s.FreqMHz = g.freq()
	s.CPUTemp = g.temps.get(ctx)
	s.Battery = g.battery.get(ctx)

	if vm, err := mem.VirtualMemoryWithContext(ctx); err == nil {
		s.MemTotal = metric.Of(float64(vm.Total))
		s.MemUsed = metric.Of(float64(vm.Used))
		s.MemAvailable = metric.Of(float64(vm.Available))
		if runtime.GOOS == "linux" {
			s.MemCached = metric.Of(float64(vm.Cached + vm.Buffers))
		} else {
			s.MemCached = metric.Unavailable("not reported on " + runtime.GOOS)
		}
	} else {
		s.MemTotal, s.MemUsed, s.MemAvailable, s.MemCached = un(err), un(err), un(err), un(err)
	}
	if sw, err := mem.SwapMemoryWithContext(ctx); err == nil {
		s.SwapTotal = metric.Of(float64(sw.Total)) // a real 0 when no swap is configured
		s.SwapUsed = metric.Of(float64(sw.Used))
	} else {
		s.SwapTotal, s.SwapUsed = un(err), un(err)
	}

	s.Disks = g.disks(ctx)
	if io, err := disk.IOCountersWithContext(ctx); err == nil {
		var r, w uint64
		names := make([]string, 0, len(io))
		for n := range io {
			names = append(names, n)
		}
		for _, n := range wholeDisks(names) {
			r += io[n].ReadBytes
			w += io[n].WriteBytes
		}
		s.DiskRead, s.DiskWrite = metric.Of(float64(r)), metric.Of(float64(w))
	} else {
		s.DiskRead, s.DiskWrite = un(err), un(err)
	}

	if ifs, err := net.IOCountersWithContext(ctx, true); err == nil {
		var rx, tx uint64
		for _, c := range ifs {
			if countedInterface(c.Name) {
				rx += c.BytesRecv
				tx += c.BytesSent
				s.Ifaces = append(s.Ifaces, Iface{Name: c.Name, Rx: c.BytesRecv, Tx: c.BytesSent})
			}
		}
		s.NetRx, s.NetTx = metric.Of(float64(rx)), metric.Of(float64(tx))
	} else {
		s.NetRx, s.NetTx = un(err), un(err)
	}

	if runtime.GOOS == "windows" {
		for i := range s.Load {
			s.Load[i] = metric.Unavailable("Windows has no load average")
		}
	} else if l, err := load.AvgWithContext(ctx); err == nil {
		s.Load = [3]metric.Value{metric.Of(l.Load1), metric.Of(l.Load5), metric.Of(l.Load15)}
	} else {
		s.Load = [3]metric.Value{un(err), un(err), un(err)}
	}
	if up, err := host.UptimeWithContext(ctx); err == nil {
		s.Uptime = metric.Of(float64(up))
	} else {
		s.Uptime = un(err)
	}
	return s, nil
}

func un(err error) metric.Value { return metric.Unavailable(err.Error()) }

// cpuTimes folds gopsutil's fields; guest time is already inside user on Linux.
func cpuTimes(t cpu.TimesStat) CPUTimes {
	idle := t.Idle + t.Iowait
	total := t.User + t.System + t.Idle + t.Nice + t.Iowait + t.Irq + t.Softirq + t.Steal
	return CPUTimes{Busy: total - idle, Total: total}
}

// freq averages the live clock of every CPU on Linux; other OSes expose only a nominal speed.
func (g *Gopsutil) freq() metric.Value {
	if runtime.GOOS != "linux" {
		return metric.Unavailable("live frequency not exposed on " + runtime.GOOS)
	}
	g.freqOnce.Do(func() {
		g.freqPaths, _ = filepath.Glob("/sys/devices/system/cpu/cpu[0-9]*/cpufreq/scaling_cur_freq")
	})
	var sum float64
	var n int
	for _, p := range g.freqPaths {
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		if khz, err := strconv.ParseFloat(strings.TrimSpace(string(b)), 64); err == nil {
			sum += khz / 1000
			n++
		}
	}
	if n == 0 {
		return metric.Unavailable("cpufreq not available (VM or container?)")
	}
	return metric.Of(sum / float64(n))
}

func (g *Gopsutil) disks(ctx context.Context) []Disk {
	g.mu.Lock()
	if time.Since(g.partsAt) > partitionsTTL {
		if p, err := disk.PartitionsWithContext(ctx, false); err == nil {
			g.parts, g.partsAt = p, time.Now()
		}
	}
	parts := g.parts
	g.mu.Unlock()

	seen := map[string]bool{}
	var out []Disk
	for _, p := range parts {
		if !realFS(p.Fstype, p.Mountpoint) || seen[p.Device] {
			continue
		}
		u, err := disk.UsageWithContext(ctx, p.Mountpoint)
		if err != nil || u.Total == 0 {
			continue
		}
		seen[p.Device] = true
		out = append(out, Disk{Mount: p.Mountpoint, Device: p.Device, FSType: p.Fstype, Total: u.Total, Used: u.Used})
	}
	return out
}

// realFS drops pseudo and read-only image filesystems that would clutter the disk list.
func realFS(fstype, mount string) bool {
	switch strings.ToLower(fstype) {
	case "squashfs", "overlay", "tmpfs", "devtmpfs", "ramfs", "autofs", "proc", "sysfs", "nsfs", "fuse.snapfuse":
		return false
	}
	if strings.HasPrefix(mount, "/snap/") || strings.HasPrefix(mount, "/var/lib/docker/") {
		return false
	}
	// macOS splits one APFS container into many volumes; keep the ones people care about.
	if runtime.GOOS == "darwin" {
		return mount == "/" || mount == "/System/Volumes/Data" || strings.HasPrefix(mount, "/Volumes/")
	}
	return true
}

// wholeDisks keeps physical disks and drops their partitions and virtual devices,
// so bytes are not counted twice (sda and sda1, nvme0n1 and nvme0n1p1).
func wholeDisks(names []string) []string {
	set := map[string]bool{}
	for _, n := range names {
		set[n] = true
	}
	var out []string
	for _, n := range names {
		if strings.HasPrefix(n, "loop") || strings.HasPrefix(n, "ram") || strings.HasPrefix(n, "zram") || strings.HasPrefix(n, "dm-") {
			continue
		}
		if isPartition(n, set) {
			continue
		}
		out = append(out, n)
	}
	return out
}

func isPartition(n string, set map[string]bool) bool {
	for base := range set {
		if base == n || !strings.HasPrefix(n, base) {
			continue
		}
		rest := strings.TrimPrefix(n[len(base):], "p")
		if rest != "" && strings.Trim(rest, "0123456789") == "" {
			return true
		}
	}
	return false
}

// countedInterface excludes loopback and bridges that mirror traffic already counted elsewhere.
func countedInterface(name string) bool {
	if name == "lo" || name == "lo0" {
		return false
	}
	for _, p := range []string{"veth", "docker", "br-", "virbr", "vnet", "cni", "flannel", "Loopback"} {
		if strings.HasPrefix(name, p) {
			return false
		}
	}
	return true
}

var _ Collector = (*Gopsutil)(nil)
