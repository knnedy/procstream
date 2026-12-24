package main

import (
	"context"
	"fmt"
	"io"
	"maps"
	"os"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/knnedy/procstream/internal/collector"
	"github.com/knnedy/procstream/internal/engine"
	"github.com/knnedy/procstream/internal/metric"
	"github.com/knnedy/procstream/internal/settings"
	"github.com/knnedy/procstream/internal/theme"
	"github.com/knnedy/procstream/internal/tui"
)

// runDoctor prints what works on this machine and why anything does not, as plain text
// that can be pasted into a bug report. It changes nothing.
func runDoctor() int {
	return doctor(os.Stdout, collector.NewGopsutil())
}

type report struct {
	w   io.Writer
	bad int
}

func (r *report) line(ok bool, name, detail string) {
	mark := "ok "
	if !ok {
		mark, r.bad = "n/a", r.bad+1
	}
	fmt.Fprintf(r.w, "  %s  %-16s %s\n", mark, name, detail)
}

// note is a fact, neither working nor missing.
func (r *report) note(name, detail string) { fmt.Fprintf(r.w, "  -    %-16s %s\n", name, detail) }

func (r *report) value(name string, v metric.Value, show func(float64) string) {
	if f, ok := v.Get(); ok {
		r.line(true, name, show(f))
		return
	}
	r.line(false, name, v.Reason())
}

func doctor(w io.Writer, c collector.Collector) int {
	ctx := context.Background()
	r := &report{w: w}
	static, _ := c.Static(ctx)
	fmt.Fprintf(w, "procstream %s on %s/%s", Version, runtime.GOOS, runtime.GOARCH)
	if static.Platform != "" {
		fmt.Fprintf(w, ", %s", static.Platform)
	}
	if static.Kernel != "" {
		fmt.Fprintf(w, ", kernel %s", static.Kernel)
	}
	fmt.Fprintf(w, "\n%s, %d logical cores\n\nTerminal\n", or(static.CPUModel, "CPU model unknown"), static.Cores)
	env := " (TERM=" + or(os.Getenv("TERM"), "unset") + ", COLORTERM=" + or(os.Getenv("COLORTERM"), "unset") + ")"
	if tui.IsTerminal(os.Stdout) {
		depth := theme.DetectDepth(os.Stdout, os.Environ())
		r.line(depth != theme.NoColor, "colour", depth.String()+env)
	} else {
		r.note("colour", "not a terminal (doctor is piped), so not detected"+env)
	}
	uni := theme.UnicodeLocale(os.Getenv)
	r.line(uni, "unicode", map[bool]string{true: "box drawing and blocks", false: "ASCII only: the locale is not UTF-8"}[uni])

	if saved, err := settings.Default().Load(); err != nil {
		r.line(false, "settings", err.Error())
	} else {
		r.note("settings", describe(saved))
	}

	e := engine.New(c, engine.Config{})
	if _, err := e.SampleSystem(ctx); err != nil {
		fmt.Fprintln(w, "\nprocstream cannot read this system:", err)
		return 1
	}
	if _, err := e.SampleProcs(ctx); err != nil {
		fmt.Fprintln(w, "\nprocstream cannot list processes:", err)
		return 1
	}
	time.Sleep(time.Second) // rates need two samples; the second pair is the steady cost
	t0 := time.Now()
	s, _ := e.SampleSystem(ctx)
	sysCost := time.Since(t0)
	t0 = time.Now()
	snap, _ := e.SampleProcs(ctx)
	procCost := time.Since(t0)

	fmt.Fprintln(w, "\nSystem")
	r.value("CPU", s.CPU, func(f float64) string { return fmt.Sprintf("%.0f%% busy, %d cores read", f*100, len(s.Cores)) })
	r.value("frequency", s.Freq, func(f float64) string { return fmt.Sprintf("%.1f GHz", f/1000) })
	r.value("temperature", s.Temp, func(f float64) string { return fmt.Sprintf("%.0f °C", f) })
	r.value("memory", s.MemUsed, func(f float64) string { return gib(metric.Of(f)) + " of " + gib(s.MemTotal) })
	r.value("cache", s.MemCached, func(f float64) string { return gib(metric.Of(f)) })
	r.value("swap", s.SwapTotal, func(f float64) string {
		if f == 0 {
			return "none configured"
		}
		return gib(s.SwapUsed) + " of " + gib(s.SwapTotal)
	})
	r.value("network", s.NetRx, func(f float64) string { return fmt.Sprintf("%d interfaces", len(s.Ifaces)) })
	r.value("disk I/O", s.DiskRead, func(f float64) string { return fmt.Sprintf("read and write rates, %d filesystems", len(s.Disks)) })
	r.value("load", s.Load[0], func(f float64) string { return fmt.Sprintf("%.2f", f) })
	if b := s.Battery; b != nil {
		r.line(true, "battery", fmt.Sprintf("%.0f%% %s", b.Percent, b.State))
	} else {
		r.line(true, "battery", "none (a desktop, or not reported)")
	}

	fmt.Fprintln(w, "\nProcesses")
	n, named, cpu, io, svc, ctr := len(snap.Procs), 0, 0, 0, 0, 0
	ioWhy := ""
	for _, p := range snap.Procs {
		if p.User != "" {
			named++
		}
		if p.CPU.OK() {
			cpu++
		}
		if p.DiskRead.OK() {
			io++
		} else if ioWhy == "" {
			ioWhy = p.DiskRead.Reason()
		}
		if p.Service != "" {
			svc++
		}
		if p.Container != "" {
			ctr++
		}
	}
	r.line(n > 0, "listed", fmt.Sprintf("%d processes", n))
	r.line(cpu > 0, "CPU per process", fmt.Sprintf("%d of %d", cpu, n))
	r.line(named == n, "owners", fmt.Sprintf("%d of %d named", named, n))
	ioDetail := fmt.Sprintf("%d of %d readable", io, n)
	if io < n && ioWhy != "" {
		ioDetail += "; others: " + ioWhy
	}
	if runtime.GOOS == "windows" {
		ioDetail += " (Windows counts network with disk here, so the column is I/O/s)"
	}
	r.line(io > 0, "disk I/O", ioDetail)
	if runtime.GOOS == "linux" {
		r.line(true, "services", fmt.Sprintf("%d processes in a systemd service, %d in a container", svc, ctr))
	}
	self, _ := collector.Identify(int32(os.Getpid()))
	in := collector.Inspect(ctx, collector.Key{PID: int32(os.Getpid()), Start: self})
	if in.FilesErr != nil {
		r.line(false, "open files", in.FilesErr.Error())
	} else {
		r.line(true, "open files", "readable (o)")
	}
	if in.SocketsErr != nil {
		r.line(false, "ports", in.SocketsErr.Error())
	} else {
		r.line(true, "ports", "readable (o, :port)")
	}

	fmt.Fprintln(w, "\nCopy")
	switch tool := tui.ClipboardTool(); {
	case os.Getenv("SSH_CONNECTION") != "":
		r.line(true, "clipboard", "over SSH: through the terminal (OSC 52)")
	case tool != "":
		r.line(true, "clipboard", tool+", and the terminal (OSC 52)")
	default:
		r.line(false, "clipboard", "no clipboard tool found: only the terminal (OSC 52), which some terminals ignore")
	}

	fmt.Fprintln(w, "\nCost")
	r.line(true, "system sample", fmt.Sprintf("%.1f ms, every 1 s", ms(sysCost)))
	r.line(true, "process scan", fmt.Sprintf("%.1f ms, every 2 s", ms(procCost)))
	hist := float64(n) * 24 * (30 * 60 / 2) / (1 << 20)
	r.line(true, "history", fmt.Sprintf("about %.0f MiB for 30 min at %d processes", hist+2, n))

	fmt.Fprintf(w, "\n%d reading(s) unavailable here; each line says why.\n", r.bad)
	return 0
}

func ms(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }

func or(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return s
}

// describe lists the remembered settings, in a fixed order.
func describe(saved map[string]string) string {
	if len(saved) == 0 {
		return "none remembered"
	}
	var out []string
	for _, k := range slices.Sorted(maps.Keys(saved)) {
		out = append(out, k+" "+saved[k])
	}
	return "remembered: " + strings.Join(out, ", ")
}
