package tui

import (
	"fmt"
	"time"

	"github.com/knnedy/procstream/internal/collector"
)

// batterySegs is the header's battery: "battery 62% · 2h10m left · 9.8 W" wide, "bat 62%" compact.
// A machine without a battery shows nothing.
func (m *Model) batterySegs(b *collector.Battery, wide bool) []seg {
	if b == nil {
		return nil
	}
	th := m.th
	pct := fmt.Sprintf("%.0f%%", b.Percent)
	ps := m.st(th.Sub)
	switch {
	case b.State == collector.Charging:
		ps = m.bold(th.OK)
	case b.State == collector.Discharging && b.Percent <= batOn:
		ps = m.bold(th.Danger)
	case b.State == collector.Discharging && b.Percent <= 20:
		ps = m.bold(th.Time)
	}
	if !wide {
		if b.State == collector.Charging {
			pct += "+"
		}
		return []seg{{"bat ", m.st(th.Muted)}, {pct, ps}}
	}
	if b.State == collector.Full {
		return []seg{{"battery full", m.st(th.Muted)}}
	}
	out := []seg{{"battery ", m.st(th.Muted)}, {pct, ps}}
	dot := m.sep()
	switch b.State {
	case collector.Charging:
		out = append(out, seg{" charging", m.st(th.OK)})
		if l, ok := b.Left.Get(); ok {
			out = append(out, dot, seg{span(time.Duration(l)*time.Second) + " to full", m.st(th.Muted)})
		}
	case collector.Discharging:
		if l, ok := b.Left.Get(); ok {
			out = append(out, dot, seg{span(time.Duration(l)*time.Second) + " left", m.st(th.Muted)})
		}
		if w, ok := b.Watts.Get(); ok && w > 0 {
			out = append(out, dot, seg{fmt.Sprintf("%.1f W", w), m.st(th.Muted)})
		}
	case collector.NotCharging:
		out = append(out, dot, seg{"plugged in", m.st(th.Muted)})
	}
	return out
}

// span is a short duration: "2h10m", "45 min", "under a minute".
func span(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "under a minute"
	case d < time.Hour:
		return fmt.Sprintf("%d min", int(d.Minutes()))
	}
	return fmt.Sprintf("%dh%02dm", int(d.Hours()), int(d.Minutes())%60)
}
