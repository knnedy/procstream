package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"sort"
	"syscall"
	"time"

	"github.com/knnedy/procstream/internal/collector"
	"github.com/knnedy/procstream/internal/engine"
	"github.com/knnedy/procstream/internal/metric"
	"github.com/knnedy/procstream/internal/tui"
	"github.com/knnedy/procstream/internal/update"
)

var Version = "dev"

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "version", "-version", "--version":
			fmt.Printf("procstream %s\n", Version)
			return
		case "update", "-update", "--update":
			os.Exit(runUpdate(os.Args[2:]))
		}
	}
	if tui.IsTerminal(os.Stdin) && tui.IsTerminal(os.Stdout) {
		if err := runTUI(); err != nil {
			fmt.Fprintln(os.Stderr, "procstream:", err)
			os.Exit(1)
		}
		return
	}
	// Piped or redirected: print one sample as text instead of drawing a UI.
	if err := printSample(); err != nil {
		fmt.Fprintln(os.Stderr, "procstream:", err)
		os.Exit(1)
	}
}

func runTUI() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	c := collector.NewGopsutil()
	static, err := c.Static(ctx)
	if err != nil {
		return err
	}
	return tui.Run(ctx, engine.New(c, engine.Config{}), static, tui.Options{})
}

func printSample() error {
	ctx := context.Background()
	e := engine.New(collector.NewGopsutil(), engine.Config{})
	// Two samples a second apart: rates need a previous counter to compare against.
	if _, err := e.SampleSystem(ctx); err != nil {
		return err
	}
	if _, err := e.SampleProcs(ctx); err != nil {
		return err
	}
	time.Sleep(time.Second)
	s, err := e.SampleSystem(ctx)
	if err != nil {
		return err
	}
	ps, err := e.SampleProcs(ctx)
	if err != nil {
		return err
	}
	fmt.Printf("cpu   %s  (%d cores, %s MHz)\n", pct(s.CPU), len(s.Cores), num(s.Freq, 0))
	fmt.Printf("mem   %s / %s  (cache %s)\n", gib(s.MemUsed), gib(s.MemTotal), gib(s.MemCached))
	fmt.Printf("swap  %s / %s\n", gib(s.SwapUsed), gib(s.SwapTotal))
	fmt.Printf("net   down %s/s  up %s/s\n", kib(s.NetRx), kib(s.NetTx))
	fmt.Printf("disk  read %s/s  write %s/s\n", kib(s.DiskRead), kib(s.DiskWrite))
	for _, d := range s.Disks {
		fmt.Printf("      %-20s %5.1f%% of %.0f GiB\n", d.Mount, float64(d.Used)/float64(d.Total)*100, float64(d.Total)/(1<<30))
	}
	sort.Slice(ps.Procs, func(i, j int) bool { return ps.Procs[i].CPU.Or(-1) > ps.Procs[j].CPU.Or(-1) })
	fmt.Printf("\n%7s  %-18s %-10s %7s %8s\n", "PID", "NAME", "USER", "CPU%", "MEM")
	for _, p := range ps.Procs[:min(8, len(ps.Procs))] {
		fmt.Printf("%7d  %-18.18s %-10.10s %7s %8s\n", p.Key.PID, p.Name, p.User, num(p.CPU, 1), gib(metric.Of(float64(p.RSS))))
	}
	fmt.Printf("\n%d processes.\n", len(ps.Procs))
	return nil
}

func pct(v metric.Value) string {
	if f, ok := v.Get(); ok {
		return fmt.Sprintf("%5.1f%%", f*100)
	}
	return "n/a (" + v.Reason() + ")"
}

func num(v metric.Value, prec int) string {
	if f, ok := v.Get(); ok {
		return fmt.Sprintf("%.*f", prec, f)
	}
	return "n/a"
}

func gib(v metric.Value) string {
	f, ok := v.Get()
	switch {
	case !ok:
		return "n/a"
	case f >= 1<<30:
		return fmt.Sprintf("%.1f GiB", f/(1<<30))
	default:
		return fmt.Sprintf("%.0f MiB", f/(1<<20))
	}
}

func kib(v metric.Value) string {
	if f, ok := v.Get(); ok {
		return fmt.Sprintf("%.1f KiB", f/(1<<10))
	}
	return "n/a (" + v.Reason() + ")"
}

// runUpdate handles `procstream update [-y]`.
func runUpdate(args []string) int {
	yes := len(args) > 0 && (args[0] == "-y" || args[0] == "--yes")
	u, err := update.New(Version, os.Stdin, os.Stdout, yes)
	if err == nil {
		err = u.Run(context.Background())
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "update failed:", err)
		return 1
	}
	return 0
}
