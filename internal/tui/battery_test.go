package tui

import (
	"strings"
	"testing"

	"github.com/knnedy/procstream/internal/collector"
	"github.com/knnedy/procstream/internal/engine"
	"github.com/knnedy/procstream/internal/metric"
)

func text(ss []seg) string {
	var b strings.Builder
	for _, s := range ss {
		b.WriteString(s.text)
	}
	return b.String()
}

func TestBatteryHeaderSaysWhatMatters(t *testing.T) {
	m := testModel()
	if m.batterySegs(nil, true) != nil {
		t.Error("no battery shows nothing")
	}
	drain := &collector.Battery{Percent: 62, State: collector.Discharging, Watts: metric.Of(9.8), Left: metric.Of(7800)}
	for wide, want := range map[bool]string{true: "battery 62% · 2h10m left · 9.8 W", false: "bat 62%"} {
		if got := text(m.batterySegs(drain, wide)); got != want {
			t.Errorf("wide=%v: %q, want %q", wide, got, want)
		}
	}
	charge := &collector.Battery{Percent: 40, State: collector.Charging, Watts: metric.Of(20), Left: metric.Of(2700)}
	if got := text(m.batterySegs(charge, true)); got != "battery 40% charging · 45 min to full" {
		t.Errorf("charging: %q", got)
	}
	if got := text(m.batterySegs(&collector.Battery{Percent: 100, State: collector.Full}, true)); got != "battery full" {
		t.Errorf("full: %q", got)
	}
}

func TestLowBatteryWarnsWhileDraining(t *testing.T) {
	at := func(state collector.ChargeState, pct float64) (string, string) {
		m := testModel()
		var hist []engine.SystemSample
		for s := 0; s < 10; s++ {
			h := sysAt(s, 0.1, 0.5)
			h.Battery = &collector.Battery{Percent: pct, State: state, Left: metric.Of(840)}
			hist = append(hist, h)
		}
		tag, segs := m.diagnose(hist[len(hist)-1], hist, build)
		return tag, text(segs)
	}
	if tag, got := at(collector.Discharging, 8); tag != "BAT" || !strings.Contains(got, "the battery is at 8%; about 14 min left") {
		t.Errorf("%s %q", tag, got)
	}
	if tag, _ := at(collector.Charging, 8); tag != "" {
		t.Error("charging at 8% is fine")
	}
	if tag, _ := at(collector.Discharging, 30); tag != "" {
		t.Error("30% is fine")
	}
}
