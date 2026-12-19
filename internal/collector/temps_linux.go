package collector

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/knnedy/procstream/internal/metric"
)

// cpuSensors are hwmon drivers for the CPU, best first, with the label that means the whole chip.
var cpuSensors = []struct{ driver, label string }{
	{"coretemp", "Package id 0"}, {"k10temp", "Tctl"}, {"k10temp", "Tdie"}, {"zenpower", "Tdie"},
	{"cpu_thermal", ""}, {"soc_thermal", ""}, {"coretemp", ""}, {"k10temp", ""}, {"acpitz", ""},
}

// cpuTemp reads the CPU temperature from /sys/class/hwmon in °C.
func cpuTemp(context.Context) metric.Value {
	return cpuTempFrom("/sys/class/hwmon")
}

func cpuTempFrom(root string) metric.Value {
	dirs, _ := filepath.Glob(filepath.Join(root, "hwmon*"))
	byDriver := map[string]string{}
	for _, d := range dirs {
		if b, err := os.ReadFile(filepath.Join(d, "name")); err == nil {
			if n := strings.TrimSpace(string(b)); byDriver[n] == "" {
				byDriver[n] = d
			}
		}
	}
	for _, s := range cpuSensors {
		d := byDriver[s.driver]
		if d == "" {
			continue
		}
		inputs, _ := filepath.Glob(filepath.Join(d, "temp*_input"))
		best, found := 0.0, false
		for _, in := range inputs {
			if s.label != "" {
				lb, _ := os.ReadFile(strings.TrimSuffix(in, "_input") + "_label")
				if strings.TrimSpace(string(lb)) != s.label {
					continue
				}
			}
			b, err := os.ReadFile(in)
			if err != nil {
				continue
			}
			milli, err := strconv.ParseFloat(strings.TrimSpace(string(b)), 64)
			if err != nil || milli <= 0 {
				continue // 0 means the sensor is not connected, not freezing
			}
			if c := milli / 1000; !found || c > best {
				best, found = c, true
			}
		}
		if found {
			return metric.Of(best)
		}
	}
	return metric.Unavailable("no CPU temperature sensor found")
}
