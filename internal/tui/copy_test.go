package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// runAll runs a command and every command a batch holds, feeding messages back.
func runAll(m *Model, cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	switch msg := cmd().(type) {
	case tea.BatchMsg:
		for _, c := range msg {
			runAll(m, c)
		}
	default:
		m.Update(msg)
	}
}

func TestCopyPreviewsAndCopiesWhatItSays(t *testing.T) {
	m, _ := killModel(t)
	var got string
	m.clip = func(s string) (string, error) { got = s; return "wl-copy", nil }
	selectName(t, m, "editor")
	press(m, "y")
	out := content(m)
	for _, want := range []string{"Copy", "PIDs", "400 401", "summary", "editor (2 processes),", "400 MiB at "} {
		if !strings.Contains(out, want) {
			t.Errorf("copy preview lacks %q", want)
		}
	}
	runAll(m, m.onKey(tea.KeyPressMsg{Code: 'p', Text: "p"}))
	if got != "400 401" || m.copy != nil || !strings.Contains(content(m), "copied PIDs 400 401") {
		t.Fatalf("p copies the PIDs: %q", got)
	}
}

func TestCopyOverSSHSaysItWentThroughTheTerminal(t *testing.T) {
	m, _ := killModel(t)
	m.clip = func(string) (string, error) { return "", errRemote }
	selectName(t, m, "sshd")
	press(m, "y", "j")
	runAll(m, m.onKey(tea.KeyPressMsg{Code: tea.KeyEnter}))
	if !strings.Contains(content(m), "through the terminal") {
		t.Fatal("over SSH the note says the terminal carried it")
	}
}
