package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime"
	"runtime/debug"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/knnedy/procstream/internal/collector"
	"github.com/knnedy/procstream/internal/demo"
	"github.com/knnedy/procstream/internal/engine"
	"github.com/knnedy/procstream/internal/metric"
	"github.com/knnedy/procstream/internal/theme"
	"github.com/knnedy/procstream/internal/tui"
	"github.com/knnedy/procstream/internal/update"
)

var Version = "dev"

func main() {
	if runtime.GOOS == "windows" {
		update.RemoveOld()
	}
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "version", "-version", "--version":
			fmt.Printf("procstream %s\n", Version)
			return
		case "update", "-update", "--update":
			os.Exit(runUpdate(os.Args[2:]))
		case "doctor", "--doctor":
			os.Exit(runDoctor())
		case "help", "-h", "-help", "--help":
			fmt.Print(usage)
			return
		}
	}
	cfg, opts, err := parseFlags(os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, "procstream:", err)
		fmt.Fprintln(os.Stderr, "Run procstream --help for the options.")
		os.Exit(2)
	}
	if opts.Demo != nil && !(tui.IsTerminal(os.Stdin) && tui.IsTerminal(os.Stdout)) {
		fmt.Fprintln(os.Stderr, "procstream: --demo needs a terminal")
		os.Exit(2)
	}
	if tui.IsTerminal(os.Stdin) && tui.IsTerminal(os.Stdout) {
		if err := runTUI(cfg, opts); err != nil {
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

const usage = `procstream: a terminal system monitor that can rewind.

Usage:
  procstream [options]      watch this machine (press ? inside for every key)
  procstream doctor         say what works on this machine, and why not
  procstream update [-y]    update to the latest release
  procstream version

Options:
  --interval 1s        how often to sample the system; processes every second interval
                       (250ms to 10s)
  --history 30m        how far back rewind reaches (1m to 2h; about 2 MiB per 10 min)
  --theme auto         auto, dark or light (auto follows the terminal's background)
  --color auto         auto, truecolor, 256, 16 or none
  --filter TEXT        start filtered, as typed after /, e.g. "cpu>10 !user:root"
  --sort cpu           cpu, mem, pid, name, user, threads, disk or growth
  --tree               start in the process tree
  --pid 1234,5678      show only these processes
  --no-mouse           leave the mouse to the terminal (for selecting text)
  --no-motion          numbers jump instead of easing
  --demo               a made-up laptop with 12 minutes of history, to try rewind and
                       every key; nothing reaches this machine's processes

Piped or redirected, procstream prints one sample as text.
`

// parseFlags reads the options; every bad value is an error naming what works instead.
func parseFlags(args []string) (engine.Config, tui.Options, error) {
	fs := flag.NewFlagSet("procstream", flag.ContinueOnError)
	fs.SetOutput(io.Discard) // errors are printed once, by main, in our words
	interval := fs.Duration("interval", time.Second, "")
	history := fs.Duration("history", 30*time.Minute, "")
	var o tui.Options
	var pids string
	fs.StringVar(&o.Theme, "theme", "auto", "")
	fs.StringVar(&o.Color, "color", "auto", "")
	fs.StringVar(&o.Filter, "filter", "", "")
	fs.StringVar(&o.Sort, "sort", "", "")
	fs.BoolVar(&o.Tree, "tree", false, "")
	fs.StringVar(&pids, "pid", "", "")
	fs.BoolVar(&o.NoMouse, "no-mouse", false, "")
	fs.BoolVar(&o.NoMotion, "no-motion", false, "")
	useDemo := fs.Bool("demo", false, "")
	var cfg engine.Config
	if err := fs.Parse(args); err != nil {
		return cfg, o, err
	}
	if fs.NArg() > 0 {
		return cfg, o, fmt.Errorf("unexpected %q", fs.Arg(0))
	}
	if *interval < 250*time.Millisecond || *interval > 10*time.Second {
		return cfg, o, fmt.Errorf("--interval %s: use 250ms to 10s", *interval)
	}
	if *history < time.Minute || *history > 2*time.Hour {
		return cfg, o, fmt.Errorf("--history %s: use 1m to 2h", *history)
	}
	for _, f := range strings.FieldsFunc(pids, func(r rune) bool { return r == ',' || r == ' ' }) {
		n, err := strconv.ParseInt(f, 10, 32)
		if err != nil || n <= 0 {
			return cfg, o, fmt.Errorf("--pid %q: not a process ID", f)
		}
		o.PIDs = append(o.PIDs, int32(n))
	}
	if _, err := theme.ParseDepth(o.Color, io.Discard, nil); err != nil {
		return cfg, o, err
	}
	cfg = engine.Config{SystemEvery: *interval, ProcsEvery: 2 * *interval, History: *history}
	if *useDemo {
		l := demo.New(time.Now().Add(-demo.Recorded))
		o.Demo, cfg.Now = l, l.Now
	}
	return cfg, o, o.Check()
}

func runTUI(cfg engine.Config, opts tui.Options) error {
	// Most of the heap is long-lived history, so collecting at the default 100% growth finds
	// little garbage; 200% halves the collections for about 10 MiB more memory.
	debug.SetGCPercent(200)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var c collector.Collector = collector.NewGopsutil()
	l, isDemo := opts.Demo.(*demo.Laptop)
	if isDemo {
		c = l
	}
	static, err := c.Static(ctx)
	if err != nil {
		return err
	}
	eng := engine.New(c, cfg)
	if isDemo {
		l.Prefill(ctx, eng)
	}
	return tui.Run(ctx, eng, static, opts)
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
