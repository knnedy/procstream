//go:build !linux

package collector

import (
	"context"
	"runtime"
	"strings"

	"github.com/knnedy/procstream/internal/metric"
	"github.com/shirou/gopsutil/v4/sensors"
)

// cpuTemp reads the hottest CPU sensor through the OS (IOKit on macOS, WMI on Windows).
func cpuTemp(ctx context.Context) metric.Value {
	ts, err := sensors.TemperaturesWithContext(ctx)
	if len(ts) == 0 {
		if runtime.GOOS == "windows" {
			return metric.Unavailable("temperatures need admin on Windows")
		}
		if err != nil {
			return metric.Unavailable(err.Error())
		}
		return metric.Unavailable("no temperature sensor found")
	}
	best, found := 0.0, false
	for pass := 0; pass < 2 && !found; pass++ {
		for _, t := range ts {
			k := strings.ToLower(t.SensorKey)
			cpu := strings.Contains(k, "cpu") || strings.Contains(k, "tdie") || strings.Contains(k, "pacc") ||
				strings.Contains(k, "eacc") || strings.Contains(k, "tc0") || strings.Contains(k, "thermal")
			if (pass == 1 || cpu) && t.Temperature > 0 && t.Temperature < 150 && (!found || t.Temperature > best) {
				best, found = t.Temperature, true // pass 1: no CPU-named sensor, take the hottest
			}
		}
	}
	if !found {
		return metric.Unavailable("no temperature sensor found")
	}
	return metric.Of(best)
}
