package collector

import (
	"context"
	"syscall"
	"unsafe"

	"github.com/knnedy/procstream/internal/metric"
)

type systemPowerStatus struct {
	ACLineStatus        byte
	BatteryFlag         byte
	BatteryLifePercent  byte
	SystemStatusFlag    byte
	BatteryLifeTime     uint32
	BatteryFullLifeTime uint32
}

var getSystemPowerStatus = syscall.NewLazyDLL("kernel32.dll").NewProc("GetSystemPowerStatus")

// readBattery asks Windows for the power status; flag 128 means no battery.
func readBattery(context.Context) *Battery {
	var s systemPowerStatus
	if r, _, _ := getSystemPowerStatus.Call(uintptr(unsafe.Pointer(&s))); r == 0 {
		return nil
	}
	if s.BatteryFlag&128 != 0 || s.BatteryFlag == 255 || s.BatteryLifePercent > 100 {
		return nil
	}
	b := &Battery{Percent: float64(s.BatteryLifePercent), Watts: metric.Unavailable("not reported on Windows"), Left: metric.Unavailable("estimating")}
	switch {
	case s.BatteryFlag&8 != 0:
		b.State = Charging
	case s.ACLineStatus == 0:
		b.State = Discharging
	case s.BatteryLifePercent == 100:
		b.State = Full
	default:
		b.State = NotCharging
	}
	if b.State == Discharging && s.BatteryLifeTime != 0xFFFFFFFF {
		b.Left = metric.Of(float64(s.BatteryLifeTime))
	}
	return b
}
