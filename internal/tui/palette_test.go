package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

func typeText(m *Model, s string) {
	for _, r := range s {
		if r == ' ' {
			press(m, "space")
			continue
		}
		press(m, string(r))
	}
}

func TestPaletteMatchesByPrefixWordAndLetters(t *testing.T) {
	first := func(q string) string { return paletteMatches(q)[0].cmd.name }
	for q, want := range map[string]string{"ki": "kill", "files": "open files", "sg": "sort growth", "port 3000": "port"} {
		if got := first(q); got != want {
			t.Errorf("%q chose %q, want %q", q, got, want)
		}
	}
	if mt := paletteMatches("port 3000")[0]; mt.arg != "3000" {
		t.Errorf("port arg = %q", mt.arg)
	}
}

func TestPaletteRunsKeysAndCommandsWithArguments(t *testing.T) {
	m, _ := killModel(t)
	selectName(t, m, "editor")
	press(m, ":")
	typeText(m, "kil")
	out := content(m)
	if !strings.Contains(out, "Commands") || !strings.Contains(out, "kill the selected or tagged") {
		t.Fatal("the palette lists the match with what it does")
	}
	press(m, "enter")
	if m.palette != nil || m.kill == nil {
		t.Fatal("kill from the palette opens the same kill dialog as x")
	}
	press(m, "esc")

	m.portOwners = func(_ context.Context, port uint32) ([]int32, bool, error) {
		if port == 3000 {
			return []int32{401}, false, nil
		}
		return nil, true, nil
	}
	press(m, ":")
	typeText(m, "port")
	press(m, "enter") // no argument yet: it asks for one
	if m.palette == nil || m.palette.text != "port " {
		t.Fatal("a command missing its argument waits for it")
	}
	typeText(m, "3000")
	if !strings.Contains(content(m), "show who listens on 3000") {
		t.Error("the argument is previewed")
	}
	run(m, m.onKey(tea.KeyPressMsg{Code: tea.KeyEnter}))
	out = content(m)
	if m.tbl.v.filter != "pid:401" || !strings.Contains(out, "port 3000: editor 401") {
		t.Fatalf("port shows its owner: filter %q", m.tbl.v.filter)
	}
	run(m, m.portCommand("22"))
	if !strings.Contains(content(m), "held by another user's process") {
		t.Error("a port held by a hidden process says so")
	}
}

func TestPaletteGoRewindsToAnAge(t *testing.T) {
	m, _ := killModel(t)
	latest := m.eng.LatestSystem().At
	m.goCommand("-2s")
	if !m.rw.on || latest.Sub(m.rw.at) != 2*time.Second {
		t.Fatalf("go -2s: on=%v at %v before latest", m.rw.on, latest.Sub(m.rw.at))
	}
	m.goCommand("soon")
	if !strings.Contains(content(m), "not a time: soon") {
		t.Error("a bad time says how to write one")
	}
}
