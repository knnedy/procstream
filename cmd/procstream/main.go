package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/knnedy/procstream/internal/metrics"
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
	// Temporary until the TUI lands: print one sample so the binary still does something useful.
	if err := printSample(); err != nil {
		fmt.Fprintln(os.Stderr, "procstream:", err)
		os.Exit(1)
	}
}

func printSample() error {
	if _, err := metrics.Collect(); err != nil { // primes CPU and network counters
		return err
	}
	time.Sleep(time.Second)
	s, err := metrics.Collect()
	if err != nil {
		return err
	}
	fmt.Printf("cpu   %5.1f%%  (%d cores)\n", s.CPU, len(s.CPUCores))
	fmt.Printf("mem   %5.1f%%  %s / %s\n", s.RAM, gib(s.RAMUsed), gib(s.RAMTotal))
	fmt.Printf("swap  %5.1f%%  %s / %s\n", s.SwapPercent, gib(s.SwapUsed), gib(s.SwapTotal))
	fmt.Printf("disk  %5.1f%%  %s / %s\n", s.DiskPercent, gib(s.DiskUsed), gib(s.DiskTotal))
	fmt.Printf("net   down %s/s  up %s/s\n", kib(s.NetRecvPerSec), kib(s.NetSentPerSec))
	fmt.Println("\nThe terminal UI is being rebuilt; this is a temporary text view.")
	return nil
}

func gib(b uint64) string { return fmt.Sprintf("%.1f GiB", float64(b)/(1<<30)) }
func kib(b uint64) string { return fmt.Sprintf("%.1f KiB", float64(b)/(1<<10)) }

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
