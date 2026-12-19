package main

import (
	"context"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"

	"github.com/charmbracelet/lipgloss"
	"github.com/knnedy/procstream/internal/config"
	"github.com/knnedy/procstream/internal/proc"
	"github.com/knnedy/procstream/internal/update"
	"github.com/knnedy/procstream/internal/ws"
)

var Version = "dev"

func lanIP() string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
	for _, iface := range ifaces {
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
			if ip = ip.To4(); ip != nil {
				return ip.String()
			}
		}
	}
	return ""
}

func printBanner(cfg *config.Config) {
	var (
		accent = lipgloss.Color("#06b6d4")
		muted  = lipgloss.Color("#6b7280")
		white  = lipgloss.Color("#e8eaf0")
		green  = lipgloss.Color("#10b981")
		bgDark = lipgloss.Color("#13161e")
	)

	logo := lipgloss.NewStyle().
		Bold(true).
		Foreground(accent).
		Render("ProcStream")

	version := lipgloss.NewStyle().
		Foreground(muted).
		Render("v" + Version)

	labelStyle := lipgloss.NewStyle().
		Foreground(muted).
		Width(10)

	urlStyle := lipgloss.NewStyle().
		Foreground(accent).
		Underline(true)

	dimStyle := lipgloss.NewStyle().
		Foreground(muted)

	dotStyle := lipgloss.NewStyle().
		Foreground(green).
		Render("●")

	uidStyle := lipgloss.NewStyle().
		Foreground(white).
		Render(fmt.Sprintf("%d", proc.CurrentUID()))

	localURL := fmt.Sprintf("http://localhost:%d", cfg.Port)
	lanURL := ""
	if ip := lanIP(); ip != "" {
		lanURL = fmt.Sprintf("http://%s:%d", ip, cfg.Port)
	}

	innerWidth := 44

	divider := lipgloss.NewStyle().
		Foreground(muted).
		Render(fmt.Sprintf("  %s", repeatChar("─", innerWidth)))

	boxStyle := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color("#1e2130")).
		Background(bgDark).
		Padding(1, 3).
		Width(innerWidth + 8)

	content := fmt.Sprintf("%s %s\n\n", logo, version) +
		fmt.Sprintf("%s %s %s\n", dotStyle, labelStyle.Render("local"), urlStyle.Render(localURL))

	if lanURL != "" {
		content += fmt.Sprintf("%s %s %s\n", dotStyle, labelStyle.Render("network"), urlStyle.Render(lanURL))
	}

	content += divider + "\n" +
		fmt.Sprintf("  %s %s  %s %s",
			dimStyle.Render("uid"),
			uidStyle,
			dimStyle.Render("interval"),
			dimStyle.Render(cfg.Interval.String()),
		)

	fmt.Println()
	fmt.Println(boxStyle.Render(content))
	fmt.Println()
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

func repeatChar(char string, n int) string {
	result := ""
	for range n {
		result += char
	}
	return result
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "-version" {
		fmt.Printf("procstream %s\n", Version)
		os.Exit(0)
	}
	if len(os.Args) > 1 && (os.Args[1] == "update" || os.Args[1] == "-update" || os.Args[1] == "--update") {
		os.Exit(runUpdate(os.Args[2:]))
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

	printBanner(cfg)

	if err := http.ListenAndServe(cfg.Addr(), mux); err != nil {
		log.Fatal(err)
	}
}
