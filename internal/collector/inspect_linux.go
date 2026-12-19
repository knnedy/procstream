package collector

import (
	"bufio"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"strconv"
	"strings"
)

// Inspect reads what exactly the process k names has open: its fds, and its sockets
// from its own network namespace (so containers are right).
func Inspect(_ context.Context, k Key) Inspection {
	var in Inspection
	if start, err := Identify(k.PID); err != nil || start != k.Start {
		in.FilesErr, in.SocketsErr = ErrExited, ErrExited
		return in
	}
	dir := fmt.Sprintf("/proc/%d/fd", k.PID)
	ents, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, fs.ErrPermission) {
			err = ErrNeedsRoot
		}
		in.FilesErr, in.SocketsErr = err, err // sockets are found through the fds
		return in
	}
	inodes := map[uint64]bool{}
	sockets := 0
	for _, e := range ents {
		link, err := os.Readlink(dir + "/" + e.Name())
		if err != nil {
			continue // closed while we looked
		}
		fd, _ := strconv.Atoi(e.Name())
		switch {
		case strings.HasPrefix(link, "socket:["):
			if ino, err := strconv.ParseUint(strings.TrimSuffix(link[8:], "]"), 10, 64); err == nil {
				inodes[ino] = true
				sockets++
			}
		case strings.HasPrefix(link, "pipe:["):
			in.Pipes++
		case strings.HasPrefix(link, "/"):
			in.Files = append(in.Files, OpenFile{FD: fd, Path: link})
		default:
			in.Other++
		}
	}
	for _, proto := range []string{"tcp", "tcp6", "udp", "udp6"} {
		for _, r := range readNet(fmt.Sprintf("/proc/%d/net/%s", k.PID, proto), proto, func(ino uint64) bool { return inodes[ino] }) {
			in.Sockets = append(in.Sockets, r.Socket)
		}
	}
	in.Other += sockets - len(in.Sockets) // unix and other sockets
	sortSockets(in.Sockets)
	return in
}

// PortOwners lists the processes holding a local port, listening or bound, as far as this
// user can see; hidden says some holder belongs to another user.
func PortOwners(_ context.Context, port uint32) (pids []int32, hidden bool, err error) {
	want := map[uint64]bool{}
	for _, proto := range []string{"tcp", "tcp6", "udp", "udp6"} {
		for _, s := range readNet("/proc/net/"+proto, proto, nil) {
			if s.Port == port && s.Listening() {
				want[s.inode] = true
			}
		}
	}
	if len(want) == 0 {
		return nil, false, nil
	}
	found := map[uint64]bool{}
	procs, err := os.ReadDir("/proc")
	if err != nil {
		return nil, false, err
	}
	for _, p := range procs {
		pid, err := strconv.Atoi(p.Name())
		if err != nil {
			continue
		}
		dir := "/proc/" + p.Name() + "/fd"
		fds, err := os.ReadDir(dir)
		if err != nil {
			continue // another user's: counted below if nothing we can see holds it
		}
		for _, fd := range fds {
			link, err := os.Readlink(dir + "/" + fd.Name())
			if err != nil || !strings.HasPrefix(link, "socket:[") {
				continue
			}
			ino, _ := strconv.ParseUint(strings.TrimSuffix(link[8:], "]"), 10, 64)
			if want[ino] {
				found[ino] = true
				pids = append(pids, int32(pid))
				break
			}
		}
	}
	return pids, len(found) < len(want), nil
}

// sockRow is a socket with the inode that ties it to an fd.
type sockRow struct {
	Socket
	inode uint64
}

var tcpStates = map[string]string{
	"01": "ESTABLISHED", "02": "SYN_SENT", "03": "SYN_RECV", "04": "FIN_WAIT1", "05": "FIN_WAIT2",
	"06": "TIME_WAIT", "07": "CLOSE", "08": "CLOSE_WAIT", "09": "LAST_ACK", "0A": "LISTEN", "0B": "CLOSING",
}

// readNet parses a /proc/net/{tcp,udp}[6] table, keeping rows whose inode keep accepts.
func readNet(path, proto string, keep func(uint64) bool) []sockRow {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []sockRow
	sc := bufio.NewScanner(f)
	sc.Scan() // header
	for sc.Scan() {
		fl := strings.Fields(sc.Text())
		if len(fl) < 10 {
			continue
		}
		ino, err := strconv.ParseUint(fl[9], 10, 64)
		if err != nil || ino == 0 || (keep != nil && !keep(ino)) {
			continue
		}
		local, port := hexAddr(fl[1])
		remote, rport := hexAddr(fl[2])
		s := Socket{Proto: proto, Local: local, Port: port}
		if rport != 0 {
			s.Remote = remote
		}
		if strings.HasPrefix(proto, "tcp") {
			s.State = tcpStates[fl[3]]
		}
		out = append(out, sockRow{s, ino})
	}
	return out
}

// hexAddr decodes "0100007F:0BB8" (each 32-bit word little-endian) to "127.0.0.1:3000".
func hexAddr(s string) (string, uint32) {
	h, p, ok := strings.Cut(s, ":")
	if !ok {
		return "", 0
	}
	port, _ := strconv.ParseUint(p, 16, 16)
	b, err := hex.DecodeString(h)
	if err != nil || len(b)%4 != 0 {
		return "", uint32(port)
	}
	for i := 0; i < len(b); i += 4 {
		b[i], b[i+1], b[i+2], b[i+3] = b[i+3], b[i+2], b[i+1], b[i]
	}
	return net.JoinHostPort(net.IP(b).String(), strconv.Itoa(int(port))), uint32(port)
}
