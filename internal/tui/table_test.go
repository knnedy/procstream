package tui

import (
	"math"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/knnedy/procstream/internal/engine"
	"github.com/knnedy/procstream/internal/theme"
	"github.com/knnedy/procstream/internal/tui/draw"
)

func press(m *Model, keys ...string) {
	for _, k := range keys {
		msg := tea.KeyPressMsg{Code: []rune(k)[0], Text: k}
		switch k {
		case "enter":
			msg = tea.KeyPressMsg{Code: tea.KeyEnter}
		case "esc":
			msg = tea.KeyPressMsg{Code: tea.KeyEscape}
		case "backspace":
			msg = tea.KeyPressMsg{Code: tea.KeyBackspace}
		case "space":
			msg = tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
		}
		m.onKey(msg)
	}
}

func tableModel(procs []engine.ProcSample) *Model {
	m := testModel()
	m.w, m.h = 160, 48
	m.tbl.bodyH = 20
	m.tbl.v.me = "kenny"
	m.refreshRows(procs, t0)
	return m
}

var t0 = time.Unix(1_800_000_000, 0)

func selName(m *Model) string {
	i := m.selIndex()
	if i < 0 {
		return ""
	}
	return m.tbl.rows[i].name
}

func TestSelectionFollowsTheProcessNotTheRow(t *testing.T) {
	m := tableModel(sample)
	press(m, "j") // go, chrome, postgres, systemd: select chrome
	if selName(m) != "chrome" {
		t.Fatalf("selected %q", selName(m))
	}
	busy := append([]engine.ProcSample(nil), sample...)
	busy[5] = proc(30, 1, 300, "postgres", "postgres", 99, 40<<20) // postgres jumps to the top
	m.refreshRows(busy, t0.Add(2*time.Second))
	if selName(m) != "chrome" || m.selIndex() != 2 {
		t.Fatalf("selection moved to %q at %d", selName(m), m.selIndex())
	}
}

func TestExitedProcessLingersThenSelectionMovesOn(t *testing.T) {
	m := tableModel(sample)
	m.tbl.v.group = false
	m.refreshRows(sample, t0)
	press(m, "g")                                                              // top: go (50%)
	gone := append(append([]engine.ProcSample(nil), sample[:4]...), sample[5]) // go (pid 20) exits; copy, never append into sample
	rows := m.refreshRows(gone, t0.Add(time.Second))
	if !rows[m.selIndex()].exited || selName(m) != "go" {
		t.Fatalf("exited row = %+v", rows[m.selIndex()])
	}
	m.refreshRows(gone, t0.Add(time.Second+exitedFor+time.Millisecond))
	if selName(m) == "go" || m.selIndex() != 0 {
		t.Fatalf("after the grace period selected %q at %d", selName(m), m.selIndex())
	}
}

func TestFilterTakesTypingIncludingQ(t *testing.T) {
	m := tableModel(sample)
	press(m, "/", "q")
	if m.tbl.v.filter != "q" || !m.tbl.filtering {
		t.Fatalf("filter = %q, typing %v: q must search, not quit", m.tbl.v.filter, m.tbl.filtering)
	}
	press(m, "backspace", "c", "h", "enter")
	m.refreshRows(sample, t0)
	if m.tbl.filtering || m.tbl.v.filter != "ch" || len(m.tbl.rows) != 1 {
		t.Fatalf("filter %q, rows %d", m.tbl.v.filter, len(m.tbl.rows))
	}
	press(m, "esc")
	m.refreshRows(sample, t0)
	if m.tbl.v.filter != "" || len(m.tbl.rows) != 4 {
		t.Fatal("esc clears the filter")
	}
}

func TestGroupingMovesSelectionToTheGroup(t *testing.T) {
	m := tableModel(sample)
	press(m, "a") // ungroup
	m.refreshRows(sample, t0)
	for selName(m) != "chrome" || m.tbl.rows[m.selIndex()].key.PID != 11 {
		press(m, "j")
		m.refreshRows(sample, t0)
		if m.selIndex() == len(m.tbl.rows)-1 {
			t.Fatal("chrome 11 not found")
		}
	}
	press(m, "a") // group again: chrome 11 lives in the chrome group
	m.refreshRows(sample, t0)
	if r := m.tbl.rows[m.selIndex()]; !r.group || r.name != "chrome" {
		t.Fatalf("selected %+v", r)
	}
}

func TestEnterOpensAndHCloses(t *testing.T) {
	m := tableModel(sample)
	press(m, "j", "enter")
	m.refreshRows(sample, t0)
	if len(m.tbl.rows) != 7 {
		t.Fatalf("open group shows %d rows, want 7", len(m.tbl.rows))
	}
	press(m, "j", "h") // on a child: closes the group and selects it
	m.refreshRows(sample, t0)
	if len(m.tbl.rows) != 4 || selName(m) != "chrome" || !m.tbl.rows[m.selIndex()].group {
		t.Fatalf("rows %d, selected %q", len(m.tbl.rows), selName(m))
	}
}

func TestSortCyclesAndReverses(t *testing.T) {
	m := tableModel(sample)
	press(m, "s")
	if m.tbl.v.sort != byMem || !m.tbl.v.desc {
		t.Fatalf("after s: %v desc=%v", m.tbl.v.sort, m.tbl.v.desc)
	}
	press(m, "s", "s")
	if m.tbl.v.sort != byName || m.tbl.v.desc {
		t.Fatal("name sorts A to Z by default")
	}
	press(m, "S")
	if !m.tbl.v.desc {
		t.Fatal("S reverses")
	}
}

func TestClickSelectsRow(t *testing.T) {
	m := tableModel(sample)
	m.tbl.bodyY = 30
	m.Update(tea.MouseClickMsg{X: 5, Y: 32, Button: tea.MouseLeft})
	if selName(m) != "postgres" {
		t.Fatalf("click on third row selected %q", selName(m))
	}
}

func TestSelectedRowIsOneSegmentWithABar(t *testing.T) {
	m := tableModel(sample)
	c := draw.New(160, 1)
	m.drawRow(c, m.columns(newLayout(160, 48), 158), 0, 0, 160, m.tbl.rows[0], nil, true)
	if c.At(0, 0).Ch != "▌" {
		t.Fatalf("bar = %q", c.At(0, 0).Ch)
	}
	for x := 1; x < 160; x++ { // every cell carries the selection background
		if theme.Hex(c.At(x, 0).BG) != theme.Hex(m.th.Sel) {
			t.Fatalf("cell %d background %s, want %s", x, theme.Hex(c.At(x, 0).BG), theme.Hex(m.th.Sel))
		}
	}
}

func TestClickingTheSelectedGroupTogglesIt(t *testing.T) {
	m := tableModel(sample)
	m.tbl.bodyY = 30
	click := tea.MouseClickMsg{X: 5, Y: 31, Button: tea.MouseLeft} // chrome
	m.Update(click)
	m.Update(click) // second click on the selected group opens it
	m.refreshRows(sample, t0)
	if len(m.tbl.rows) != 7 {
		t.Fatalf("after opening: %d rows", len(m.tbl.rows))
	}
	m.Update(click)
	m.refreshRows(sample, t0)
	if len(m.tbl.rows) != 4 {
		t.Fatalf("after closing: %d rows", len(m.tbl.rows))
	}
}

func TestSparkScaleIsAbsoluteAndReadable(t *testing.T) {
	if !math.IsNaN(sparkLevel(1.5)) {
		t.Fatal("under 2% is blank")
	}
	low, mid, full := sparkLevel(12), sparkLevel(50), sparkLevel(250)
	if !(low > 0.3 && low < mid && mid < full && full == 1) {
		t.Fatalf("levels 12%%=%.2f 50%%=%.2f 250%%=%.2f", low, mid, full)
	}
}

func TestColumnsAlwaysFitThePanel(t *testing.T) {
	m := tableModel(sample)
	for _, wh := range [][3]int{{160, 48, 104}, {120, 40, 74}, {80, 24, 76}, {200, 50, 140}} {
		cols := m.columns(newLayout(wh[0], wh[1]), wh[2])
		n := 0
		for i, c := range cols {
			n += c.w + colGap(cols, i)
		}
		if n > wh[2]+1 { // the last gap may hang past the edge
			t.Errorf("%dx%d: columns need %d cells, panel has %d", wh[0], wh[1], n, wh[2])
		}
	}
}

func TestSelectionStaysOnTopUntilTheUserPicks(t *testing.T) {
	m := tableModel(sample)
	top := selName(m)
	m.tbl.sel = m.tbl.rows[2].id // set by an earlier refresh, not by the user
	m.refreshRows(sample, t0)
	if selName(m) != top {
		t.Fatalf("before any key the top row stays selected, got %q", selName(m))
	}
	press(m, "j")
	picked := selName(m)
	m.refreshRows(sample, t0)
	if selName(m) != picked {
		t.Fatal("after j the selection follows the chosen process")
	}
}
