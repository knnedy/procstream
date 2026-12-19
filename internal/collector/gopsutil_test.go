package collector

import (
	"context"
	"slices"
	"testing"
)

func TestWholeDisksDropsPartitionsAndVirtual(t *testing.T) {
	got := wholeDisks([]string{"sda", "sda1", "sda2", "nvme0n1", "nvme0n1p1", "nvme0n1p12", "loop3", "dm-0", "zram0", "mmcblk0", "mmcblk0p1"})
	slices.Sort(got)
	want := []string{"mmcblk0", "nvme0n1", "sda"}
	if !slices.Equal(got, want) {
		t.Fatalf("wholeDisks = %v, want %v", got, want)
	}
}

func TestCountedInterface(t *testing.T) {
	for name, want := range map[string]bool{
		"wlp9s0": true, "eth0": true, "en0": true, "Wi-Fi": true,
		"lo": false, "lo0": false, "docker0": false, "veth12ab": false, "br-1a2b": false, "virbr0": false,
	} {
		if got := countedInterface(name); got != want {
			t.Errorf("countedInterface(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestRealFS(t *testing.T) {
	if realFS("squashfs", "/snap/core/1") || realFS("tmpfs", "/run") || realFS("overlay", "/var/lib/docker/x") {
		t.Fatal("pseudo filesystems must be dropped")
	}
}

// TestSystemOnThisMachine runs the real collector; it checks shape, not exact numbers.
func TestSystemOnThisMachine(t *testing.T) {
	g := NewGopsutil()
	ctx := context.Background()
	s, err := g.System(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if s.CPU.Total <= 0 || s.CPU.Busy < 0 || s.CPU.Busy > s.CPU.Total {
		t.Fatalf("cpu times = %+v", s.CPU)
	}
	if len(s.Cores) == 0 {
		t.Fatal("no per-core times")
	}
	if v, ok := s.MemTotal.Get(); !ok || v <= 0 {
		t.Fatalf("mem total = %v", s.MemTotal)
	}
	if !s.NetRx.OK() {
		t.Fatalf("net rx unavailable: %s", s.NetRx.Reason())
	}
	var rx uint64
	for _, f := range s.Ifaces {
		if f.Name == "" || !countedInterface(f.Name) {
			t.Fatalf("interface %+v should not be listed", f)
		}
		rx += f.Rx
	}
	if float64(rx) != s.NetRx.Or(-1) {
		t.Fatalf("interfaces add up to %d, total says %v", rx, s.NetRx)
	}
	st, _ := g.Static(ctx)
	if st.Cores <= 0 || st.OS == "" {
		t.Fatalf("static = %+v", st)
	}
	t.Logf("static %+v", st)
	t.Logf("freq %v, cached %v, load %v, disks %d", s.FreqMHz, s.MemCached, s.Load[0], len(s.Disks))
}
