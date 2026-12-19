package draw

import (
	"fmt"
	"math"
	"time"

	"github.com/knnedy/procstream/internal/metric"
)

// Bytes formats a size in binary units, one decimal under 10: "512 B", "1.5 KiB", "12 GiB".
func Bytes(v float64) string {
	if math.IsNaN(v) || v < 0 {
		return "n/a"
	}
	units := []string{"B", "KiB", "MiB", "GiB", "TiB", "PiB"}
	i := 0
	for v >= 1000 && i < len(units)-1 { // at most three digits: "1.0 MiB", never "1023 KiB"
		v /= 1024
		i++
	}
	switch {
	case i == 0:
		return fmt.Sprintf("%.0f B", v)
	case v < 9.95:
		return fmt.Sprintf("%.1f %s", v, units[i])
	}
	return fmt.Sprintf("%.0f %s", v, units[i])
}

// Size formats a metric.Value of bytes, or "n/a".
func Size(v metric.Value) string {
	if f, ok := v.Get(); ok {
		return Bytes(f)
	}
	return "n/a"
}

// Rate formats bytes per second, or "n/a".
func Rate(v metric.Value) string {
	if f, ok := v.Get(); ok {
		return Bytes(f) + "/s"
	}
	return "n/a"
}

// Percent formats a share in [0,1] as a percentage, one decimal under 10.
func Percent(v metric.Value) string {
	f, ok := v.Get()
	if !ok {
		return "n/a"
	}
	return pct(f * 100)
}

// CorePercent formats a percentage of one core (it can pass 100 on many cores).
func CorePercent(v metric.Value) string {
	f, ok := v.Get()
	if !ok {
		return "n/a"
	}
	return pct(f)
}

func pct(p float64) string {
	if p < 9.95 {
		return fmt.Sprintf("%.1f%%", p)
	}
	return fmt.Sprintf("%.0f%%", p)
}

// Ago formats how far back a moment is: "12s ago", "1m12s ago", "now" under a second.
func Ago(d time.Duration) string {
	d = d.Round(time.Second)
	switch {
	case d < time.Second:
		return "now"
	case d < time.Minute:
		return fmt.Sprintf("%ds ago", int(d.Seconds()))
	}
	if d >= time.Hour { // past an hour, seconds are noise: "2h 11m ago", "3d 4h ago"
		return Uptime(d) + " ago"
	}
	m, s := int(d.Minutes()), int(d.Seconds())%60
	if s == 0 {
		return fmt.Sprintf("%dm ago", m)
	}
	return fmt.Sprintf("%dm%02ds ago", m, s)
}

// Uptime formats a long duration with its two largest units: "3d 4h", "5h 12m", "9m".
func Uptime(d time.Duration) string {
	days, h, m := int(d.Hours())/24, int(d.Hours())%24, int(d.Minutes())%60
	switch {
	case days > 0:
		return fmt.Sprintf("%dd %dh", days, h)
	case h > 0:
		return fmt.Sprintf("%dh %dm", h, m)
	}
	return fmt.Sprintf("%dm", m)
}
