package tui

import (
	"maps"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func viewModel(o Options) *Model {
	m := testModel()
	m = New(m.eng, m.static, nil, m.th, o)
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 48})
	m.View()
	return m
}

func TestOnlyChangedViewChoicesAreRemembered(t *testing.T) {
	m := viewModel(Options{Sort: "mem", Tree: true})
	if ch := m.viewChanges(); len(ch) != 0 {
		t.Errorf("options given for one run are not choices: %v", ch)
	}
	press(m, "4", "S")
	if ch := m.viewChanges(); !maps.Equal(ch, map[string]string{"chart": "disk", "sort": "mem", "order": "asc"}) {
		t.Errorf("chart and direction: %v", ch)
	}
	press(m, "t", "/")
	typeText(m, "secret")
	press(m, "enter")
	ch := m.viewChanges()
	if ch["list"] != "apps" {
		t.Errorf("leaving the tree: %v", ch)
	}
	for k, v := range ch {
		if strings.Contains(k+v, "secret") {
			t.Error("a filter is never remembered")
		}
	}
	m = viewModel(Options{})
	m.showPIDs([]int32{42})
	if ch := m.viewChanges(); len(ch) != 0 {
		t.Errorf("looking up a PID changes no setting: %v", ch)
	}
}

func TestRememberedViewComesBack(t *testing.T) {
	for _, v := range []map[string]string{
		{"sort": "name", "order": "desc", "list": "tree", "chart": "network"},
		{"sort": "growth", "order": "asc", "list": "all", "chart": "cpu"},
		{"sort": "user", "order": "asc", "list": "apps", "chart": "memory"},
	} {
		for k, val := range v {
			if err := CheckView(k, val); err != nil {
				t.Error(err)
			}
		}
		m := viewModel(Options{View: v})
		if now := m.viewNow(); !maps.Equal(now, v) || len(m.viewChanges()) != 0 {
			t.Errorf("started with %v, shows %v", v, now)
		}
	}
	if CheckView("chart", "gpu") == nil || CheckView("future", "x") != nil {
		t.Error("a bad value is reported; an unknown name is left for a newer version")
	}
	if m := viewModel(Options{Note: "ignored remembered chart"}); !strings.Contains(content(m), "ignored remembered chart") {
		t.Error("the note is shown at the start")
	}
}
