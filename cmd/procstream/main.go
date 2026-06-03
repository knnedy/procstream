package main

import (
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"

	"github.com/knnedy/procstream/internal/config"
	"github.com/knnedy/procstream/internal/proc"
	"github.com/knnedy/procstream/internal/ws"
)

// Version is set at build time by GoReleaser via -ldflags.
// Falls back to "dev" when built without GoReleaser.
var Version = "dev"

// lanIP returns the first non-loopback IPv4 address found on the machine.
// This is the address other devices on the LAN can use to reach the server.
func lanIP() string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
	for _, iface := range ifaces {
		// skip loopback and interfaces that are down
		if iface.Flags&net.FlagLoopback != 0 || iface.Flags&net.FlagUp == 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			var ip net.IP
			switch v := addr.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			if ip == nil || ip.IsLoopback() {
				continue
			}
			// only return IPv4 addresses
			if ip = ip.To4(); ip != nil {
				return ip.String()
			}
		}
	}
	return ""
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "-version" {
		fmt.Printf("procstream %s\n", Version)
		os.Exit(0)
	}

	cfg := config.Parse()

	hub := ws.NewHub(cfg.Interval)
	go hub.Run()

	subFS, err := fs.Sub(staticFiles, "out")
	if err != nil {
		log.Fatal(err)
	}

	mux := http.NewServeMux()
	mux.Handle("/", http.FileServer(http.FS(subFS)))
	mux.HandleFunc("/ws", hub.ServeWS)
	mux.HandleFunc("/kill", proc.HandleKill)

	// ANSI Color constants for readability
	const (
		g = "\033[32m" // Green
		c = "\033[36m" // Cyan
		d = "\033[2m"  // Dim
		r = "\033[0m"  // Reset
	)

	fmt.Println()
	fmt.Printf("  %sProcStream%s %s%s%s\n", g, r, d, Version, r)
	fmt.Printf("  %suid: %d%s\n\n", d, proc.CurrentUID(), r)

	fmt.Printf("  %s➜%s  Local:   %shttp://localhost:%d%s\n", c, r, c, cfg.Port, r)
	if ip := lanIP(); ip != "" {
		fmt.Printf("  %s➜%s  Network: %shttp://%s:%d%s\n", d, r, c, ip, cfg.Port, r)
	}
	fmt.Println()

	if err := http.ListenAndServe(cfg.Addr(), mux); err != nil {
		log.Fatal(err)
	}
}
