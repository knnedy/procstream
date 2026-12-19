package collector

import (
	"errors"
	"slices"
	"strings"
)

// Socket is one network endpoint a process holds.
type Socket struct {
	Proto  string // tcp, tcp6, udp, udp6
	Local  string // address:port
	Remote string // empty when listening
	Port   uint32 // the local port
	State  string // LISTEN, ESTABLISHED, ...; empty for udp
}

// Listening says the socket waits for connections (any bound udp counts).
func (s Socket) Listening() bool {
	return s.State == "LISTEN" || (strings.HasPrefix(s.Proto, "udp") && s.Remote == "")
}

// OpenFile is one file a process has open.
type OpenFile struct {
	FD   int // -1 when the OS does not say
	Path string
}

// Inspection is what a process has open, read on demand. Each part is either filled or
// says why it is unavailable; counts are -1 when unknown.
type Inspection struct {
	Sockets    []Socket
	SocketsErr error
	Files      []OpenFile
	FilesErr   error
	Pipes      int
	Other      int // unix sockets, event fds and the like
}

// ErrNeedsRoot means the OS hides this from other users: run with sudo to see it.
var ErrNeedsRoot = errors.New("needs root (another user's process)")

// ErrNoTool means a system tool this OS needs (lsof on macOS) is missing or too slow.
var ErrNoTool = errors.New("unavailable: lsof is missing or did not answer")

// sortSockets puts listening sockets first, then by port.
func sortSockets(s []Socket) {
	slices.SortFunc(s, func(a, b Socket) int {
		if a.Listening() != b.Listening() {
			if a.Listening() {
				return -1
			}
			return 1
		}
		if a.Port != b.Port {
			return int(a.Port) - int(b.Port)
		}
		return strings.Compare(a.Remote, b.Remote)
	})
}
