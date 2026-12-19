package collector

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func hwmon(t *testing.T, root, dir, name string, temps map[string]string) {
	t.Helper()
	d := filepath.Join(root, dir)
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(d, "name"), []byte(name+"\n"), 0o644)
	i := 1
	for label, milli := range temps {
		p := filepath.Join(d, "temp"+string(rune('0'+i)))
		os.WriteFile(p+"_input", []byte(milli+"\n"), 0o644)
		if label != "" {
			os.WriteFile(p+"_label", []byte(label+"\n"), 0o644)
		}
		i++
	}
}

func TestCPUTempPrefersThePackageSensor(t *testing.T) {
	root := t.TempDir()
	hwmon(t, root, "hwmon0", "acpitz", map[string]string{"": "27800"})
	hwmon(t, root, "hwmon1", "coretemp", map[string]string{"Package id 0": "61000", "Core 0": "64000", "Core 1": "58000"})
	if v, ok := cpuTempFrom(root).Get(); !ok || v != 61 {
		t.Fatalf("got %v %v, want the package's 61", v, ok)
	}
}

func TestCPUTempFallsBackAndNeverFakesAZero(t *testing.T) {
	root := t.TempDir()
	hwmon(t, root, "hwmon0", "acpitz", map[string]string{"": "45000"})
	if v, _ := cpuTempFrom(root).Get(); v != 45 {
		t.Fatalf("fallback: got %v", v)
	}
	empty := t.TempDir()
	hwmon(t, empty, "hwmon0", "coretemp", map[string]string{"Package id 0": "0"})
	if v := cpuTempFrom(empty); v.OK() || v.Reason() == "" {
		t.Fatalf("a 0 reading is a disconnected sensor, reported unavailable: %v", v)
	}
}

func TestCPUTempOnThisMachine(t *testing.T) {
	v := cpuTemp(context.Background())
	t.Logf("CPU temperature: %v", v)
	if c, ok := v.Get(); ok && (c < 5 || c > 120) {
		t.Fatalf("implausible %v °C", c)
	}
}
