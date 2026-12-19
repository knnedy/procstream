// Package collector reads raw system and process counters from the OS.
// It reports cumulative counters; the engine turns them into rates.
package collector

import (
	"context"
	"errors"
	"time"

	"github.com/knnedy/procstream/internal/metric"
)

// Collector is the only thing that talks to the OS. Implementations must be safe to call
// from one goroutine at a time; the engine never calls them concurrently.
type Collector interface {
	// Static returns facts that do not change while running.
	Static(ctx context.Context) (Static, error)
	// System returns machine-wide counters at one moment.
	System(ctx context.Context) (System, error)
	// Processes returns every process visible to this user.
	Processes(ctx context.Context) ([]Proc, error)
	// Cmdline returns a process's command line; the engine asks once per new process.
	Cmdline(ctx context.Context, pid int32) (string, error)
}

// Static facts about the machine.
type Static struct {
	Hostname string
	OS       string // runtime.GOOS
	Platform string // e.g. "ubuntu 26.04"
	Kernel   string
	CPUModel string
	Cores    int // logical CPUs
}

// CPUTimes are cumulative seconds since boot for one logical CPU (or all, for the total).
type CPUTimes struct {
	Busy  float64
	Total float64
}

// System is one snapshot of machine-wide counters.
type System struct {
	At      time.Time
	CPU     CPUTimes   // all CPUs together
	Cores   []CPUTimes // per logical CPU; empty if unavailable
	FreqMHz metric.Value
	CPUTemp metric.Value // °C, the CPU package (or hottest CPU sensor)
	Battery *Battery     // nil when the machine has none

	MemTotal     metric.Value // bytes
	MemUsed      metric.Value
	MemAvailable metric.Value
	MemCached    metric.Value
	SwapTotal    metric.Value
	SwapUsed     metric.Value

	Disks     []Disk
	DiskRead  metric.Value // cumulative bytes across physical disks
	DiskWrite metric.Value
	NetRx     metric.Value // cumulative bytes across non-loopback interfaces
	NetTx     metric.Value
	Ifaces    []Iface // the interfaces counted in NetRx and NetTx

	Load   [3]metric.Value
	Uptime metric.Value // seconds
}

// Iface is one network interface's cumulative byte counters.
type Iface struct {
	Name   string
	Rx, Tx uint64
}

// Disk is one mounted filesystem.
type Disk struct {
	Mount  string
	Device string
	FSType string
	Total  uint64
	Used   uint64
}

// Proc is one process at one moment.
type Proc struct {
	PID     int32
	PPID    int32
	Name    string
	UID     int32   // -1 when unknown
	User    string  // empty when unknown
	Start   int64   // start time in ms since epoch; with PID it identifies a process across PID reuse
	CPUTime float64 // cumulative user+system seconds
	RSS     uint64  // bytes
	Threads int32
	State   State // StateUnknown where the OS gives no cheap way to read it
	// Cumulative bytes read and written (storage on Linux, all I/O on Windows), or why not.
	DiskRead, DiskWrite metric.Value
	Service             string // systemd unit without ".service" (Linux), else empty
	UserService         bool   // the unit is the user's, not the system's
	Container           string // "docker 3f2a9c1b12ab", "podman …", "kubernetes …"; empty if none
}

// State is what a process is doing, as the kernel reports it.
type State uint8

const (
	StateUnknown  State = iota
	StateRunning        // on a CPU or ready to run
	StateSleeping       // waiting for something (most processes, most of the time)
	StateDiskWait       // uninterruptible wait, usually on disk I/O
	StateStopped        // paused by a signal or a debugger
	StateZombie         // exited, waiting for its parent to collect it
	StateIdle           // an idle kernel thread
)

func (s State) String() string {
	return [...]string{"", "running", "sleeping", "waiting on disk", "stopped", "zombie", "idle"}[min(int(s), 6)]
}

// Key identifies a process across PID reuse.
type Key struct {
	PID   int32
	Start int64
}

// Key returns the process identity.
func (p Proc) Key() Key { return Key{p.PID, p.Start} }

// ErrExited means the process is gone (or a zombie waiting to be reaped).
var ErrExited = errors.New("process has exited")
