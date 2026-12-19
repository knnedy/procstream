package tui

import (
	"context"
	"runtime"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/knnedy/procstream/internal/collector"
)

func fakeInspect(_ context.Context, k collector.Key) collector.Inspection {
	if k.PID == 300 { // sshd: root's
		return collector.Inspection{SocketsErr: collector.ErrNeedsRoot, FilesErr: collector.ErrNeedsRoot}
	}
	return collector.Inspection{
		Sockets: []collector.Socket{
			{Proto: "tcp", Local: "127.0.0.1:3000", Port: 3000, State: "LISTEN"},
			{Proto: "tcp", Local: "10.0.0.2:51000", Remote: "140.82.112.4:443", Port: 51000, State: "ESTABLISHED"},
		},
		Files: []collector.OpenFile{{FD: 3, Path: "/home/dev/notes.txt"}},
		Pipes: 2, Other: 5,
	}
}

func TestOpenShowsPortsConnectionsAndFiles(t *testing.T) {
	m, _ := killModel(t)
	m.inspect = fakeInspect
	selectName(t, m, "editor")
	cmd := m.onKey(keyPress("o"))
	if !strings.Contains(content(m), "reading") {
		t.Fatal("o shows reading while it reads in the background")
	}
	run(m, cmd)
	out := content(m)
	for _, want := range []string{"Open", "editor · 2 processes", "LISTENING · 2", "127.0.0.1:3000", "CONNECTIONS · 2", "140.82.112.4:443", "established", "FILES · 2", "/home/dev/notes.txt", "4 pipes", "10 other"} {
		if !strings.Contains(out, want) {
			t.Errorf("overlay lacks %q", want)
		}
	}
	press(m, "esc")
	if m.insp != nil {
		t.Fatal("esc closes it")
	}
}

func TestOpenSaysWhenTheOSHidesIt(t *testing.T) {
	m, _ := killModel(t)
	m.inspect = fakeInspect
	selectName(t, m, "sshd")
	run(m, m.onKey(keyPress("o")))
	if !strings.Contains(content(m), "hidden: another user's process (run ProcStream with sudo to see it)") {
		t.Fatal("a hidden process says why, never an empty list")
	}
}

func TestDetailsListPortsTheProcessListensOn(t *testing.T) {
	if runtime.GOOS == "darwin" {
		t.Skip("macOS needs lsof for ports, too slow to run every 5 s: details leave them to o")
	}
	m, _ := killModel(t)
	m.inspect = fakeInspect
	press(m, "a") // every process, so editor is one process
	content(m)
	selectName(t, m, "editor")
	content(m)
	run(m, m.portsCmd())
	if !strings.Contains(content(m), "listens   3000") {
		t.Fatal("details name the ports the process listens on")
	}
}

func keyPress(k string) tea.KeyPressMsg { return tea.KeyPressMsg{Code: []rune(k)[0], Text: k} }
