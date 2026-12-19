package collector

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func supply(t *testing.T, root, name string, files map[string]string) {
	t.Helper()
	d := filepath.Join(root, name)
	os.MkdirAll(d, 0o755)
	for f, v := range files {
		os.WriteFile(filepath.Join(d, f), []byte(v+"\n"), 0o644)
	}
}

func TestBatteryFromEnergyAndPower(t *testing.T) {
	root := t.TempDir()
	supply(t, root, "AC", map[string]string{"type": "Mains", "online": "0"})
	supply(t, root, "BAT0", map[string]string{"type": "Battery", "status": "Discharging",
		"energy_now": "30000000", "energy_full": "60000000", "power_now": "10000000"})
	b := batteryFrom(root)
	if b == nil || b.Percent != 50 || b.State != Discharging {
		t.Fatalf("%+v", b)
	}
	if w, _ := b.Watts.Get(); w != 10 {
		t.Errorf("watts %v", w)
	}
	if l, _ := b.Left.Get(); l != 3*3600 {
		t.Errorf("30 Wh at 10 W is 3 h, got %v s", l)
	}
}

func TestBatteryFromChargeCurrentAndVoltage(t *testing.T) {
	root := t.TempDir()
	supply(t, root, "BAT0", map[string]string{"type": "Battery", "status": "Charging",
		"charge_now": "1000000", "charge_full": "4000000", "current_now": "1500000", "voltage_now": "12000000"})
	supply(t, root, "hidpp_battery_0", map[string]string{"type": "Battery", "scope": "Device", "capacity": "5"})
	b := batteryFrom(root)
	if b == nil || b.Percent != 25 || b.State != Charging {
		t.Fatalf("a mouse battery is not the system's: %+v", b)
	}
	if l, _ := b.Left.Get(); l != 2*3600 {
		t.Errorf("3 Ah to fill at 1.5 A is 2 h, got %v s", l)
	}
}

func TestNoBatteryIsNone(t *testing.T) {
	root := t.TempDir()
	supply(t, root, "AC", map[string]string{"type": "Mains"})
	if b := batteryFrom(root); b != nil {
		t.Fatalf("a desktop has no battery, got %+v", b)
	}
}

func TestCombineDrainingWins(t *testing.T) {
	if s := combine([]ChargeState{Full, Discharging}); s != Discharging {
		t.Error(s)
	}
	if s := combine([]ChargeState{Full, Full}); s != Full {
		t.Error(s)
	}
}

func TestBatteryOnThisMachine(t *testing.T) {
	t.Logf("battery: %+v", readBattery(context.Background()))
}
