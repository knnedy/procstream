//go:build linux

package collector

import (
	"context"
	"math"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/shirou/gopsutil/v4/process"
)

func TestParseStatHandlesParensAndSpacesInName(t *testing.T) {
	line := "1234 (my (weird) proc) S 1 1234 1234 0 -1 4194560 100 0 0 0 250 50 0 0 20 0 7 0 98765 1000000 300 18446744073709551615 0 0 0 0 0 0 0 0 0 0 0 0 17 2 0 0 0 0 0"
	s, err := parseStat([]byte(line))
	if err != nil {
		t.Fatal(err)
	}
	if s.comm != "my (weird) proc" || s.ppid != 1 || s.utime != 250 || s.stime != 50 || s.threads != 7 || s.startTicks != 98765 || s.rssPages != 300 {
		t.Fatalf("parsed %+v", s)
	}
}

// TestProcessesMatchGopsutil checks the /proc fast path against gopsutil for real processes.
func TestProcessesMatchGopsutil(t *testing.T) {
	ctx := context.Background()
	procs, err := NewGopsutil().Processes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(procs) < 5 {
		t.Fatalf("only %d processes", len(procs))
	}
	self := int32(os.Getpid())
	checked := 0
	for _, p := range procs {
		if p.PID != self && p.PID != 1 && checked > 20 {
			continue
		}
		gp, err := process.NewProcess(p.PID)
		if err != nil {
			continue
		}
		ct, err := gp.CreateTime()
		if err != nil {
			continue
		}
		if math.Abs(float64(ct-p.Start)) > 1500 {
			t.Errorf("pid %d start %d, gopsutil %d", p.PID, p.Start, ct)
		}
		if mi, err := gp.MemoryInfo(); err == nil && p.PID == self && mi.RSS == 0 {
			t.Errorf("self rss 0")
		}
		if pp, err := gp.Ppid(); err == nil && pp != p.PPID {
			t.Errorf("pid %d ppid %d, gopsutil %d", p.PID, p.PPID, pp)
		}
		if n, err := gp.Name(); err == nil && p.PID == self && n != p.Name {
			t.Errorf("self name %q, gopsutil %q", p.Name, n)
		}
		checked++
	}
	var me *Proc
	for i := range procs {
		if procs[i].PID == self {
			me = &procs[i]
		}
	}
	if me == nil || me.User == "" || me.UID < 0 || me.Threads < 1 || me.RSS == 0 {
		t.Fatalf("self = %+v", me)
	}
	if cl, err := NewGopsutil().Cmdline(ctx, self); err != nil || cl == "" {
		t.Fatalf("cmdline %q %v", cl, err)
	}
}

func BenchmarkProcesses(b *testing.B) {
	g := NewGopsutil()
	ctx := context.Background()
	g.Processes(ctx) // warm caches, as every tick after the first is
	b.ResetTimer()
	for b.Loop() {
		if _, err := g.Processes(ctx); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkSystem(b *testing.B) {
	g := NewGopsutil()
	ctx := context.Background()
	for b.Loop() {
		if _, err := g.System(ctx); err != nil {
			b.Fatal(err)
		}
	}
}

func TestLinuxStateLetters(t *testing.T) {
	for c, want := range map[byte]State{'R': StateRunning, 'S': StateSleeping, 'D': StateDiskWait, 'T': StateStopped, 't': StateStopped, 'Z': StateZombie, 'I': StateIdle, 'X': StateUnknown} {
		if got := linuxState(c); got != want {
			t.Errorf("%c = %v, want %v", c, got, want)
		}
	}
	procs, err := NewGopsutil().Processes(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range procs {
		if p.PID == int32(os.Getpid()) && p.State != StateRunning && p.State != StateSleeping {
			t.Fatalf("this test process is %q, want running or sleeping", p.State)
		}
	}
}

func TestOwnProcessDiskIOCounts(t *testing.T) {
	path := "/proc/" + strconv.Itoa(os.Getpid()) + "/io"
	_, w0, _, ok := readIO(path)
	if !ok {
		t.Fatal("our own io must be readable")
	}
	f, err := os.CreateTemp(".", "iotest") // the package folder is on disk; /tmp is often RAM
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Remove(f.Name()) })
	f.Write(make([]byte, 1<<20))
	f.Sync() // write_bytes counts what reaches storage, so flush it
	f.Close()
	if _, w1, _, _ := readIO(path); w1 < w0+1<<20 {
		t.Skipf("write_bytes went %v -> %v; tmpfs does not count as disk", w0, w1)
	}
	procs, _ := NewGopsutil().Processes(context.Background())
	for _, p := range procs {
		if p.PID == 1 && os.Geteuid() != 0 && p.DiskRead.OK() {
			t.Error("init's io is another user's: it must say why, not read")
		}
	}
}

func TestCancelledWritesDoNotCount(t *testing.T) {
	var m procMeta
	steps := []struct{ w, c, want float64 }{
		{100, 20, 80},  // first read: what was not cancelled
		{150, 20, 130}, // 50 more written
		{150, 90, 130}, // a temp file dropped: never runs backwards
		{400, 90, 380},
		{450, 300, 380}, // more cancelled than written this time
	}
	for i, s := range steps {
		if got := m.netWrites(s.w, s.c); got != s.want {
			t.Fatalf("step %d: got %v, want %v", i, got, s.want)
		}
	}
}

func TestDiskstatsBytes(t *testing.T) {
	got := parseDiskstats(" 259       0 nvme0n1 1000 5 2048 300 400 6 4096 500 0 700 800\n   7       0 loop0 1428 0 2856 10 0 0 0 0 0 20 10\nshort line\n")
	if got["nvme0n1"] != [2]uint64{2048 * 512, 4096 * 512} || got["loop0"][0] != 2856*512 || len(got) != 2 {
		t.Fatalf("%v", got)
	}
	if live, err := diskBytes(context.Background()); err != nil || len(live) == 0 {
		t.Fatalf("this machine's /proc/diskstats: %v %v", live, err)
	}
}

func TestParseIOAndReadInto(t *testing.T) {
	in := "rchar: 9\nwchar: 8\nsyscr: 7\nsyscw: 6\nread_bytes: 4096\nwrite_bytes: 8192\ncancelled_write_bytes: 1024\n"
	if r, w, c, ok := parseIO([]byte(in)); !ok || r != 4096 || w != 8192 || c != 1024 {
		t.Fatalf("got %v %v %v %v", r, w, c, ok)
	}
	if _, _, _, ok := parseIO([]byte("rchar: 9\n")); ok {
		t.Fatal("no storage counters: not readable, never zeros")
	}
	want, _ := os.ReadFile("/proc/self/status") // bigger than the first buffer: it must grow
	buf, err := readInto("/proc/self/status", make([]byte, 0, 64))
	if err != nil || len(buf) < len(want)/2 || !strings.HasPrefix(string(buf), "Name:") {
		t.Fatalf("readInto: %d bytes, %v", len(buf), err)
	}
	if _, err := readInto("/proc/does-not-exist/stat", buf); err == nil {
		t.Fatal("a missing file is an error")
	}
}
