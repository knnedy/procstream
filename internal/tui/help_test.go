package tui

import (
	"strings"
	"testing"
)

func TestHelpListsKeysAndLightsTheCurrentMode(t *testing.T) {
	m, _ := killModel(t)
	if !strings.Contains(content(m), "help") {
		t.Fatal("the key bar always offers ? help")
	}
	press(m, "?")
	out := content(m)
	for _, want := range []string{"Keys", "Move", "Act", "Rewind", "follow, pinned on top", "ports and open files", "state:zombie"} {
		if !strings.Contains(out, want) {
			t.Errorf("help lacks %q", want)
		}
	}
	if strings.Contains(out, "● now") || strings.Contains(out, "* now") {
		t.Error("nothing is tagged, so no group is lit")
	}
	press(m, "x") // keys other than scroll and close do nothing under help
	if m.kill != nil {
		t.Fatal("help is modal")
	}
	press(m, "esc")
	if m.help != nil {
		t.Fatal("esc closes help")
	}
	press(m, "space", "?")
	if !strings.Contains(content(m), "Act  ● now") && !strings.Contains(content(m), "Act  * now") {
		t.Error("with a tag, Act is lit")
	}
}
