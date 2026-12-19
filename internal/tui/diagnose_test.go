package tui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/knnedy/procstream/internal/collector"
	"github.com/knnedy/procstream/internal/engine"
	"github.com/knnedy/procstream/internal/metric"
)

func dproc(pid, ppid int32, name string, cpu float64, rss uint64) engine.ProcSample {
	return engine.ProcSample{Key: collector.Key{PID: pid, Start: 1}, PPID: ppid, Name: name, UID: 1000, User: "dev", CPU: metric.Of(cpu), RSS: rss}
}

// build: a terminal running a shell running cargo, which runs three compilers; plus firefox.
var build = []engine.ProcSample{
	dproc(1, 0, "systemd", 0, 0),
	dproc(10, 1, "ptyxis", 1, 100<<20),
	dproc(11, 10, "bash", 0, 5<<20),
	dproc(20, 11, "cargo", 40, 90<<20),
	dproc(21, 20, "rustc", 98, 600<<20),
	dproc(22, 20, "rustc", 97, 500<<20),
	dproc(23, 22, "cc", 15, 30<<20),
	dproc(30, 1, "firefox", 5, 2<<30),
	dproc(31, 30, "firefox", 2, 400<<20),
}

func TestFamiliesStopAtShellsAndTerminals(t *testing.T) {
	fs := families(build, nil)
	cargo := fs[collector.Key{PID: 20, Start: 1}]
	if cargo == nil || cargo.members != 4 || cargo.cpu != 250 {
		t.Fatalf("cargo family = %+v", cargo)
	}
	if fs[collector.Key{PID: 11, Start: 1}].members != 1 {
		t.Fatal("bash must not own the build typed into it")
	}
	if ff := fs[collector.Key{PID: 30, Start: 1}]; ff.members != 2 {
		t.Fatalf("firefox family = %+v", ff)
	}
	other := append([]engine.ProcSample{}, build...)
	other[4].UID = 0 // a root child is its own family
	if fs := families(other, nil); fs[collector.Key{PID: 20, Start: 1}].members != 3 {
		t.Fatal("a family never crosses users")
	}
}

func sysAt(sec int, cpu, mem float64) engine.SystemSample {
	cores := make([]metric.Value, 4)
	return engine.SystemSample{At: t0.Add(time.Duration(sec) * time.Second), CPU: metric.Of(cpu), Cores: cores,
		MemUsed: metric.Of(mem * 100), MemTotal: metric.Of(100), DiskRead: metric.Of(0), DiskWrite: metric.Of(0),
		SwapTotal: metric.Of(0), SwapUsed: metric.Of(0)}
}

func diag(m *Model, cpu, mem float64) (string, string) {
	var hist []engine.SystemSample
	for s := 0; s < 10; s++ {
		hist = append(hist, sysAt(s, cpu, mem))
	}
	tag, segs := m.diagnose(hist[len(hist)-1], hist, build)
	var b strings.Builder
	for _, s := range segs {
		b.WriteString(s.text)
	}
	return tag, b.String()
}

func TestWhatsWrongNamesTheFamilyAndItsCores(t *testing.T) {
	m := testModel()
	tag, text := diag(m, 0.85, 0.5)
	if tag != "CPU" || !strings.HasPrefix(text, "cargo (4 processes) is using 2.5 of 4 cores") {
		t.Fatalf("%s: %q", tag, text)
	}
	if m.diag.culprit != (collector.Key{PID: 20, Start: 1}) {
		t.Fatalf("culprit = %+v", m.diag.culprit)
	}
	if tag, _ := diag(m, 0.65, 0.5); tag != "CPU" {
		t.Fatal("between the thresholds the line stays on (no flicker)")
	}
	if tag, text := diag(m, 0.5, 0.5); tag != "" || !strings.HasPrefix(text, "all quiet") {
		t.Fatalf("below the off threshold: %s %q", tag, text)
	}
}

func TestFullMemoryOutranksCPUAndNamesTheGrower(t *testing.T) {
	m := testModel()
	m.tbl.v.growth = map[collector.Key]float64{{PID: 31, Start: 1}: 900 << 20}
	tag, text := diag(m, 0.9, 0.96)
	if tag != "MEM" || !strings.HasPrefix(text, "firefox (2 processes) grew +900 MiB in 10 min") || !strings.Contains(text, "memory 96% full") {
		t.Fatalf("%s: %q", tag, text)
	}
}

func TestWSelectsTheCulprit(t *testing.T) {
	m := testModel()
	m.w, m.h = 160, 48
	m.tbl.v.me = "dev"
	m.refreshRows(build, t0)
	diag(m, 0.85, 0.5)
	m.Update(tea.KeyPressMsg{Code: 'w', Text: "w"})
	if selName(m) != "cargo" {
		t.Fatalf("w selected %q", selName(m))
	}
}

func TestHotCPUJoinsTheCPULineOrStandsAlone(t *testing.T) {
	at := func(cpu, temp float64) (string, string) {
		m := testModel()
		var hist []engine.SystemSample
		for s := 0; s < 10; s++ {
			h := sysAt(s, cpu, 0.5)
			h.Temp = metric.Of(temp)
			hist = append(hist, h)
		}
		tag, segs := m.diagnose(hist[len(hist)-1], hist, build)
		var b strings.Builder
		for _, s := range segs {
			b.WriteString(s.text)
		}
		return tag, b.String()
	}
	if tag, text := at(0.85, 93); tag != "CPU" || !strings.Contains(text, "4 cores · 93°C") {
		t.Errorf("busy and hot: %s %q", tag, text)
	}
	if tag, text := at(0.1, 94); tag != "HOT" || !strings.Contains(text, "94°C while mostly idle; check the fan") {
		t.Errorf("idle and hot: %s %q", tag, text)
	}
	if tag, _ := at(0.1, 80); tag != "" {
		t.Errorf("80°C is normal: %s", tag)
	}
}

func TestBusyDiskNamesWhoIsDoingIt(t *testing.T) {
	was := ioIsDisk
	ioIsDisk = true // as on Linux and macOS, whatever this test runs on
	defer func() { ioIsDisk = was }()
	m := testModel()
	mib := float64(1 << 20)
	procs := []engine.ProcSample{
		{Key: collector.Key{PID: 50, Start: 1}, PPID: 1, Name: "rsync", User: "dev", UID: 1000, CPU: metric.Of(5),
			DiskRead: metric.Of(2 * mib), DiskWrite: metric.Of(60 * mib)},
		{Key: collector.Key{PID: 60, Start: 1}, PPID: 1, Name: "firefox", User: "dev", UID: 1000, CPU: metric.Of(5),
			DiskRead: metric.Of(0), DiskWrite: metric.Of(mib)},
		{Key: collector.Key{PID: 70, Start: 1}, PPID: 1, Name: "updatedb", User: "root", UID: 0, CPU: metric.Of(5),
			DiskRead: metric.Unavailable("needs root (another user's)"), DiskWrite: metric.Unavailable("x")},
	}
	var hist []engine.SystemSample
	for s := 0; s < 10; s++ {
		h := sysAt(s, 0.2, 0.5)
		h.DiskRead, h.DiskWrite = metric.Of(3*mib), metric.Of(70*mib)
		hist = append(hist, h)
	}
	tag, segs := m.diagnose(hist[len(hist)-1], hist, procs)
	if got := text(segs); tag != "DISK" || !strings.Contains(got, "writing 70 MiB/s · mostly rsync at 62 MiB/s") {
		t.Fatalf("%s %q", tag, got)
	}
	if m.diag.culprit.PID != 50 {
		t.Error("w selects rsync")
	}
	r := procRow(procs[0], "dev")
	if got := m.diskFact(r); got != "read 2.0 MiB/s · write 60 MiB/s" {
		t.Errorf("details: %q", got)
	}
	if got := m.diskFact(procRow(procs[2], "dev")); got != "n/a: needs root (another user's)" {
		t.Errorf("unreadable says why: %q", got)
	}

	ioIsDisk = false // Windows: a process's I/O includes its network, so it cannot be blamed for the disk
	m.diag = diagState{}
	tag, segs = m.diagnose(hist[len(hist)-1], hist, procs)
	if got := text(segs); tag != "DISK" || strings.Contains(got, "rsync") {
		t.Fatalf("%s %q", tag, got)
	}
	if m.diag.culprit.PID != 0 || byDisk.title() != "I/O/s" {
		t.Error(byDisk.title())
	}
}
