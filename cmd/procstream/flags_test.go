package main

import (
	"strings"
	"testing"
	"time"
)

func TestParseFlags(t *testing.T) {
	cfg, o, err := parseFlags(strings.Fields("--interval 500ms --history 1h --sort mem --tree --pid 12,34 --filter cpu>5 --no-motion --theme light --color 256"))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.SystemEvery != 500*time.Millisecond || cfg.ProcsEvery != time.Second || cfg.History != time.Hour {
		t.Errorf("config %+v", cfg)
	}
	if o.Sort != "mem" || !o.Tree || len(o.PIDs) != 2 || o.PIDs[1] != 34 || o.Filter != "cpu>5" || !o.NoMotion || o.Theme != "light" {
		t.Errorf("options %+v", o)
	}
	cfg, o, err = parseFlags(nil)
	if err != nil || cfg.SystemEvery != time.Second || cfg.History != 30*time.Minute || o.Demo != nil || cfg.Now != nil {
		t.Errorf("defaults: %+v %v", cfg, err)
	}
	cfg, o, err = parseFlags([]string{"--demo"})
	if err != nil || o.Demo == nil || cfg.Now == nil {
		t.Errorf("--demo: the made-up laptop answers and keeps the clock: %v", err)
	}
}

func TestBadFlagsSayWhatWorks(t *testing.T) {
	for args, want := range map[string]string{
		"--interval 50ms": "use 250ms to 10s",
		"--history 5h":    "use 1m to 2h",
		"--sort speed":    "use cpu, mem, pid",
		"--pid abc":       "not a process ID",
		"--color rainbow": "use auto, truecolor, 256, 16 or none",
		"--theme sepia":   "use auto, dark or light",
		"--filter cpu>>":  "not understood",
		"--bogus":         "flag provided but not defined",
		"extra":           `unexpected "extra"`,
	} {
		_, _, err := parseFlags(strings.Fields(args))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", args, err, want)
		}
	}
}
