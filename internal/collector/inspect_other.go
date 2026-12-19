//go:build !linux

package collector

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"net"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"

	gnet "github.com/shirou/gopsutil/v4/net"
	"github.com/shirou/gopsutil/v4/process"
)

// toolWait bounds each on-demand system call or tool (lsof can be slow on macOS).
const toolWait = 2 * time.Second

// Inspect reads what the process k names has open, through gopsutil and, on macOS, lsof.
func Inspect(ctx context.Context, k Key) Inspection {
	in := Inspection{Pipes: -1, Other: -1}
	if start, err := Identify(k.PID); err != nil || start != k.Start {
		in.FilesErr, in.SocketsErr = ErrExited, ErrExited
		return in
	}
	ctx, cancel := context.WithTimeout(ctx, toolWait)
	defer cancel()
	conns, err := gnet.ConnectionsPidWithContext(ctx, "inet", k.PID)
	if err != nil {
		in.SocketsErr = toolErr(err)
	}
	for _, c := range conns {
		in.Sockets = append(in.Sockets, fromConn(c))
	}
	sortSockets(in.Sockets)
	switch runtime.GOOS {
	case "darwin":
		in.Files, in.FilesErr = lsofFiles(ctx, k.PID)
	case "windows":
		p, err := process.NewProcessWithContext(ctx, k.PID)
		if err == nil {
			var files []process.OpenFilesStat
			if files, err = p.OpenFilesWithContext(ctx); err == nil {
				for _, f := range files {
					in.Files = append(in.Files, OpenFile{FD: int(f.Fd), Path: f.Path})
				}
			}
		}
		in.FilesErr = toolErr(err)
	default:
		in.FilesErr = errors.New("unavailable on " + runtime.GOOS)
	}
	return in
}

// PortOwners lists the processes holding a local port, listening or bound.
func PortOwners(ctx context.Context, port uint32) ([]int32, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, toolWait)
	defer cancel()
	conns, err := gnet.ConnectionsWithContext(ctx, "inet")
	if err != nil {
		return nil, false, toolErr(err)
	}
	var pids []int32
	hidden := false
	for _, c := range conns {
		s := fromConn(c)
		if s.Port != port || !s.Listening() {
			continue
		}
		if c.Pid <= 0 {
			hidden = true // the OS would not say whose it is
			continue
		}
		pids = append(pids, c.Pid)
	}
	return pids, hidden, nil
}

func fromConn(c gnet.ConnectionStat) Socket {
	proto := "tcp"
	if c.Type == 2 { // SOCK_DGRAM
		proto = "udp"
	}
	if c.Family == 23 || c.Family == 30 || strings.Contains(c.Laddr.IP, ":") { // AF_INET6 on Windows, macOS
		proto += "6"
	}
	s := Socket{Proto: proto, Local: net.JoinHostPort(c.Laddr.IP, strconv.Itoa(int(c.Laddr.Port))), Port: c.Laddr.Port}
	if c.Raddr.Port != 0 {
		s.Remote = net.JoinHostPort(c.Raddr.IP, strconv.Itoa(int(c.Raddr.Port)))
	}
	if proto[:3] == "tcp" {
		s.State = strings.ToUpper(c.Status)
	}
	return s
}

// lsofFiles lists a process's open regular files with lsof (macOS has no other way
// without CGO); missing or slow lsof is reported, never faked.
func lsofFiles(ctx context.Context, pid int32) ([]OpenFile, error) {
	out, err := exec.CommandContext(ctx, "lsof", "-nP", "-a", "-p", strconv.Itoa(int(pid)), "-d", "^txt", "-Ffn").Output()
	if err != nil && len(out) == 0 {
		return nil, toolErr(err)
	}
	var files []OpenFile
	fd := -1
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, "f"):
			fd, _ = strconv.Atoi(line[1:])
			if fd == 0 && line[1:] != "0" {
				fd = -1 // cwd, rtd and the like
			}
		case strings.HasPrefix(line, "n/") && fd >= 0:
			files = append(files, OpenFile{FD: fd, Path: line[1:]})
		}
	}
	return files, nil
}

func toolErr(err error) error {
	var ee *exec.Error
	if errors.As(err, &ee) || errors.Is(err, context.DeadlineExceeded) {
		return ErrNoTool
	}
	if err != nil && strings.Contains(strings.ToLower(err.Error()), "access") {
		return ErrNeedsRoot
	}
	return err
}
