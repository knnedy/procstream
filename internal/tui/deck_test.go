package tui

import (
	"math"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/knnedy/procstream/internal/collector"
	"github.com/knnedy/procstream/internal/engine"
	"github.com/knnedy/procstream/internal/metric"
	"github.com/knnedy/procstream/internal/theme"
)

func TestNumberKeysSwitchTheChart(t *testing.T) {
	m := testModel()
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 48})
	for k, want := range map[string]int{"2": chartMem, "3": chartNet, "4": chartDisk, "1": chartCPU} {
		press(m, k)
		if m.chart != want {
			t.Fatalf("key %s: chart %d, want %d", k, m.chart, want)
		}
	}
	press(m, "3")
	if !strings.Contains(content(m), "╭─ NETWORK · last") {
		t.Fatal("the big chart is titled with the metric it shows")
	}
}

func TestClickingATileOpensItsChart(t *testing.T) {
	m := testModel()
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 48})
	m.View()
	m.Update(tea.MouseClickMsg{X: 85, Y: 4, Button: tea.MouseLeft}) // third tile
	if m.chart != chartNet {
		t.Fatalf("chart %d after clicking the network tile", m.chart)
	}
}

func TestEveryTileIsLabelledAtBothSizes(t *testing.T) {
	for _, wh := range [][2]int{{160, 48}, {120, 40}, {80, 24}} {
		m := testModel()
		m.Update(tea.WindowSizeMsg{Width: wh[0], Height: wh[1]})
		out := content(m)
		for _, name := range chartNames {
			if !strings.Contains(out, name) {
				t.Errorf("%dx%d: no %s tile", wh[0], wh[1], name)
			}
		}
		if !strings.Contains(out, "HISTORY") || !strings.Contains(out, "Processes") {
			t.Errorf("%dx%d: history bar or process panel missing", wh[0], wh[1])
		}
	}
}

func TestManyCoresShareBarsShowingTheBusiest(t *testing.T) {
	m := testModel()
	cores := make([]metric.Value, 16)
	for i := range cores {
		cores[i] = metric.Of(0.1)
	}
	cores[5] = metric.Of(0.9)
	bars := m.coreBars(engine.SystemSample{Cores: cores})
	if len(bars) != maxCoreBars || bars[2].label != "4-5" || bars[2].v != 0.9 {
		t.Fatalf("bars = %+v", bars)
	}
	if four := m.coreBars(engine.SystemSample{Cores: cores[:4]}); len(four) != 4 || four[3].label != "c3" {
		t.Fatalf("four cores = %+v", four)
	}
}

func TestWindowLabelReadsNaturally(t *testing.T) {
	m := testModel()
	for d, want := range map[time.Duration]string{45 * time.Second: "last 45 s", 2 * time.Minute: "last 2 min", 150 * time.Second: "last 2½ min"} {
		if got := m.windowLabel(d); got != want {
			t.Errorf("windowLabel(%v) = %q, want %q", d, got, want)
		}
	}
	m.th = theme.New(theme.Dark, theme.ANSI16, false)
	if got := m.windowLabel(150 * time.Second); got != "last 2.5 min" {
		t.Errorf("ASCII label = %q", got)
	}
}

func TestUnknownValuesSayNA(t *testing.T) {
	if v := sizeValue(metric.Unavailable("no data"), "/s"); v.text != "n/a" || v.num != "" {
		t.Fatalf("unavailable = %+v", v)
	}
	if v := sizeValue(metric.Of(6.1*(1<<30)), ""); v.num != "6.1" || v.unit != "GiB" {
		t.Fatalf("6.1 GiB = %+v", v)
	}
}

func TestDetailsPanelSitsBesideTheListWhenWide(t *testing.T) {
	m := testModel()
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 48})
	if !strings.Contains(content(m), "Nothing selected") {
		t.Fatal("wide screens show the details panel, even with nothing selected")
	}
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	if strings.Contains(content(m), "Nothing selected") {
		t.Fatal("80x24 has no room for the details panel")
	}
}

func TestRootDiskNamesTheWholeDevice(t *testing.T) {
	s := engine.SystemSample{Disks: []collector.Disk{
		{Mount: "/boot", Device: "/dev/sda1", Total: 100, Used: 10},
		{Mount: "/", Device: "/dev/nvme0n1p2", Total: 100, Used: 41},
	}}
	if got, _ := rootDisk(s, "·"); got != "nvme0n1 · 41%" {
		t.Fatalf("rootDisk = %q", got)
	}
	if _, ok := rootDisk(engine.SystemSample{}, "·"); ok {
		t.Fatal("no disks: nothing to name")
	}
}

func TestCoresFactReadsLikeASentence(t *testing.T) {
	for v, want := range map[float64]string{0.5: "idle", 40: "40% of one core", 98: "one full core", 371: "3.7 cores"} {
		if got := coresFact(v); got != want {
			t.Errorf("coresFact(%v) = %q, want %q", v, got, want)
		}
	}
}

func TestBucketKeepsSpikesAndGaps(t *testing.T) {
	now := t0
	pts := []engine.Point{
		{At: now.Add(-110 * time.Second), Value: metric.Of(5)},
		{At: now.Add(-108 * time.Second), Value: metric.Of(80)}, // same cell: the spike wins
		{At: now, Value: metric.Of(20)},
	}
	b := bucket(pts, 20, procSpan, now)
	if b[1] != 80 || b[19] != 20 || !math.IsNaN(b[10]) {
		t.Fatalf("bucket = %v", b)
	}
}

func TestQuitIsAlwaysOnTheKeyBar(t *testing.T) {
	for _, wh := range [][2]int{{80, 24}, {120, 30}, {160, 48}} {
		m := testModel()
		m.Update(tea.WindowSizeMsg{Width: wh[0], Height: wh[1]})
		lines := strings.Split(content(m), "\n")
		if last := lines[len(lines)-1]; !strings.Contains(last, " q  quit") {
			t.Errorf("%dx%d: key bar %q has no quit", wh[0], wh[1], last)
		}
	}
}

func TestPlainTerminalsGetReadableNumbers(t *testing.T) {
	m := testModel()
	m.th = theme.New(theme.Dark, theme.NoColor, false)
	m.Update(tea.WindowSizeMsg{Width: 150, Height: 37})
	out := content(m)
	if strings.Contains(out, "###") {
		t.Fatal("no block-font digits in ASCII: they read as ###")
	}
}

func TestBusiestInterfaceIsNamed(t *testing.T) {
	at := func(s int, rx, eth float64) engine.SystemSample {
		return engine.SystemSample{At: t0.Add(time.Duration(s) * time.Second), Ifaces: []engine.IfaceRate{
			{Name: "eth0", Rx: metric.Of(eth), Tx: metric.Of(0)}, {Name: "wlan0", Rx: metric.Of(rx), Tx: metric.Of(0)}}}
	}
	hist := []engine.SystemSample{at(0, 0, 9e9), at(10, 500, 0), at(11, 700, 10)}
	if got := busiestIface(hist, t0.Add(5*time.Second)); got != "wlan0" {
		t.Fatalf("busiest = %q, want wlan0 (eth0's burst is outside the window)", got)
	}
	if got := busiestIface(hist[:1], t0.Add(5*time.Second)); got != "eth0" {
		t.Fatalf("no traffic in the window: first interface, got %q", got)
	}
	if busiestIface(nil, t0) != "" {
		t.Fatal("no interfaces: no name")
	}
}

func TestEnterOpensDetailsOverTheSmallScreen(t *testing.T) {
	m := tableModel(sample)
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	for i, r := range m.tbl.rows {
		if !r.group {
			m.tbl.sel, m.tbl.picked = m.tbl.rows[i].id, true
			break
		}
	}
	press(m, "enter")
	if !m.detailsOpen || !strings.Contains(content(m), "esc  close") {
		t.Fatal("enter on a process opens details at 80x24")
	}
	press(m, "esc")
	if m.detailsOpen {
		t.Fatal("esc closes the details overlay")
	}
}
