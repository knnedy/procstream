package collector

import (
	"context"
	"errors"
	"net"
	"os"
	"slices"
	"testing"
)

func self(t *testing.T) Key {
	t.Helper()
	start, err := Identify(int32(os.Getpid()))
	if err != nil {
		t.Fatal(err)
	}
	return Key{PID: int32(os.Getpid()), Start: start}
}

func TestInspectFindsOwnFilesAndListeningPort(t *testing.T) {
	f, err := os.CreateTemp(t.TempDir(), "inspect")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	port := uint32(ln.Addr().(*net.TCPAddr).Port)

	in := Inspect(context.Background(), self(t))
	if in.FilesErr != nil || in.SocketsErr != nil {
		t.Fatal(in.FilesErr, in.SocketsErr)
	}
	if !slices.ContainsFunc(in.Files, func(o OpenFile) bool { return o.Path == f.Name() }) {
		t.Errorf("open file %s not found in %v", f.Name(), in.Files)
	}
	i := slices.IndexFunc(in.Sockets, func(s Socket) bool { return s.Port == port })
	if i < 0 || !in.Sockets[i].Listening() || in.Sockets[i].Local != ln.Addr().String() {
		t.Fatalf("listening socket %d not found in %+v", port, in.Sockets)
	}
	pids, _, err := PortOwners(context.Background(), port)
	if err != nil || !slices.Contains(pids, int32(os.Getpid())) {
		t.Fatalf("port %d owners = %v, %v", port, pids, err)
	}
}

func TestInspectSaysWhenItNeedsRootOrTheProcessIsGone(t *testing.T) {
	if os.Geteuid() != 0 {
		start, _ := Identify(1)
		if in := Inspect(context.Background(), Key{PID: 1, Start: start}); !errors.Is(in.FilesErr, ErrNeedsRoot) {
			t.Errorf("init's files: %v, want needs root", in.FilesErr)
		}
	}
	k := self(t)
	k.Start++ // a reused PID is not the process we saw
	if in := Inspect(context.Background(), k); !errors.Is(in.FilesErr, ErrExited) {
		t.Errorf("stale key: %v", in.FilesErr)
	}
}

func TestHexAddr(t *testing.T) {
	for in, want := range map[string]string{
		"0100007F:0BB8":                         "127.0.0.1:3000",
		"00000000:0050":                         "0.0.0.0:80",
		"00000000000000000000000001000000:1F90": "[::1]:8080",
	} {
		if got, _ := hexAddr(in); got != want {
			t.Errorf("hexAddr(%s) = %s, want %s", in, got, want)
		}
	}
}
