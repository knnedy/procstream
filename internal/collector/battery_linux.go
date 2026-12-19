package collector

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/knnedy/procstream/internal/metric"
)

func readBattery(context.Context) *Battery { return batteryFrom("/sys/class/power_supply") }

// batteryFrom sums every system battery under root. Packs report energy (µWh, µW) or
// charge (µAh, µA, with µV), depending on the firmware.
func batteryFrom(root string) *Battery {
	dirs, _ := filepath.Glob(filepath.Join(root, "*"))
	var now, full, power float64
	var states []ChargeState
	found, havePower := false, false
	for _, d := range dirs {
		read := func(name string) (float64, bool) {
			b, err := os.ReadFile(filepath.Join(d, name))
			if err != nil {
				return 0, false
			}
			v, err := strconv.ParseFloat(strings.TrimSpace(string(b)), 64)
			return v, err == nil
		}
		text := func(name string) string {
			b, _ := os.ReadFile(filepath.Join(d, name))
			return strings.TrimSpace(string(b))
		}
		if text("type") != "Battery" || text("scope") == "Device" { // skip mice and headsets
			continue
		}
		volts, haveV := read("voltage_now")
		n, ok1 := read("energy_now")
		f, ok2 := read("energy_full")
		if !ok1 || !ok2 {
			cn, c1 := read("charge_now")
			cf, c2 := read("charge_full")
			if !c1 || !c2 || !haveV {
				if pct, ok := read("capacity"); ok { // only a percentage: weigh it as one pack of 100
					n, f, ok1, ok2 = pct, 100, true, true
				}
			} else {
				n, f, ok1, ok2 = cn*volts/1e6, cf*volts/1e6, true, true
			}
		}
		if !ok1 || !ok2 || f <= 0 {
			continue
		}
		found = true
		now, full = now+n, full+f
		if p, ok := read("power_now"); ok {
			power, havePower = power+p, true
		} else if cur, ok := read("current_now"); ok && haveV {
			power, havePower = power+cur*volts/1e6, true
		}
		states = append(states, chargeState(text("status")))
	}
	if !found {
		return nil
	}
	b := &Battery{Percent: min(100, now/full*100), State: combine(states)}
	b.Watts, b.Left = metric.Unavailable("not reported"), metric.Unavailable("not reported")
	if havePower {
		b.Watts = metric.Of(power / 1e6)
	}
	if havePower && power > 0 {
		switch b.State {
		case Discharging:
			b.Left = metric.Of(now / power * 3600)
		case Charging:
			b.Left = metric.Of((full - now) / power * 3600)
		}
	}
	return b
}

func chargeState(s string) ChargeState {
	switch s {
	case "Charging":
		return Charging
	case "Discharging":
		return Discharging
	case "Full":
		return Full
	case "Not charging":
		return NotCharging
	}
	return ChargeUnknown
}

// combine says what the packs do together: draining wins (the machine is on battery),
// then charging, then held, and full only when every pack is.
func combine(ss []ChargeState) ChargeState {
	rank := map[ChargeState]int{ChargeUnknown: 0, Full: 1, NotCharging: 2, Charging: 3, Discharging: 4}
	out := ChargeUnknown
	for _, s := range ss {
		if rank[s] > rank[out] {
			out = s
		}
	}
	return out
}
