package main

import (
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/knnedy/procstream/internal/engine"
	"github.com/knnedy/procstream/internal/tui"
)

func parseOpts(args []string) (engine.Config, tui.Options, error) {
	st, err := parseFlags(args, nil)
	return st.cfg, st.opts, err
}

func TestRememberedSettings(t *testing.T) {
	saved := map[string]string{"interval": "2s", "theme": "light", "no-mouse": "true", "sort": "name", "order": "desc", "list": "tree", "chart": "disk"}
	parse := func(line string, saved map[string]string) started {
		st, err := parseFlags(strings.Fields(line), saved)
		if err != nil {
			t.Fatalf("%s: %v", line, err)
		}
		return st
	}
	st := parse("", saved)
	if st.cfg.SystemEvery != 2*time.Second || st.cfg.ProcsEvery != 4*time.Second || st.opts.Theme != "light" || !st.opts.NoMouse || st.opts.View["list"] != "tree" || st.opts.Note != "" {
		t.Errorf("remembered: %+v", st)
	}
	st = parse("--interval 1s --no-mouse=false --sort cpu --tree=false", saved) // even a default, when given
	if st.cfg.SystemEvery != time.Second || st.opts.NoMouse || st.opts.Theme != "light" || len(st.opts.View) != 1 || st.save != nil {
		t.Errorf("a given option wins and is not kept: %+v", st)
	}
	if st = parse("--demo", saved); st.cfg.SystemEvery != time.Second || st.opts.Theme != "auto" || len(st.opts.View) != 0 {
		t.Errorf("the demo ignores settings: %+v", st)
	}
	st = parse("", map[string]string{"interval": "1ms", "theme": "light", "chart": "gpu", "future": "x"})
	if st.cfg.SystemEvery != time.Second || st.opts.Theme != "light" || !strings.Contains(st.opts.Note, "interval, chart") || strings.Contains(st.opts.Note, "future") {
		t.Errorf("bad values are skipped and named: %+v", st.opts)
	}
	st = parse("--theme dark --interval 1500ms --sort memory --tree --save", saved)
	want := map[string]string{"theme": "dark", "interval": "1.5s", "sort": "mem", "order": "desc", "list": "tree"}
	if !maps.Equal(st.save, want) {
		t.Errorf("--save keeps %v, want %v", st.save, want)
	}
	if again := parse("", st.save); again.cfg.SystemEvery != 1500*time.Millisecond || again.opts.Note != "" {
		t.Errorf("what is kept reads back: %+v", again)
	}
}

func TestParseFlags(t *testing.T) {
	cfg, o, err := parseOpts(strings.Fields("--interval 500ms --history 1h --sort mem --tree --pid 12,34 --filter cpu>5 --no-motion --theme light --color 256"))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.SystemEvery != 500*time.Millisecond || cfg.ProcsEvery != time.Second || cfg.History != time.Hour {
		t.Errorf("config %+v", cfg)
	}
	if o.Sort != "mem" || !o.Tree || len(o.PIDs) != 2 || o.PIDs[1] != 34 || o.Filter != "cpu>5" || !o.NoMotion || o.Theme != "light" {
		t.Errorf("options %+v", o)
	}
	cfg, o, err = parseOpts(nil)
	if err != nil || cfg.SystemEvery != time.Second || cfg.History != 30*time.Minute || o.Demo != nil || cfg.Now != nil {
		t.Errorf("defaults: %+v %v", cfg, err)
	}
	cfg, o, err = parseOpts([]string{"--demo"})
	if err != nil || o.Demo == nil || cfg.Now == nil {
		t.Errorf("--demo: the made-up laptop answers and keeps the clock: %v", err)
	}
}

func TestBadFlagsSayWhatWorks(t *testing.T) {
	for args, want := range map[string]string{
		"--interval 50ms":                 "use 250ms to 10s",
		"--history 5h":                    "use 1m to 2h",
		"--sort speed":                    "use cpu, mem, pid",
		"--pid abc":                       "not a process ID",
		"--color rainbow":                 "use auto, truecolor, 256, 16 or none",
		"--theme sepia":                   "use auto, dark or light",
		"--filter cpu>>":                  "not understood",
		"--bogus":                         "flag provided but not defined",
		"extra":                           `unexpected "extra"`,
		"--save":                          "give it the options to keep",
		"--filter x --theme light --save": "never kept",
		"--demo --theme light --save":     "the demo keeps no settings",
		"--reset --tree":                  "works alone",
	} {
		_, _, err := parseOpts(strings.Fields(args))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", args, err, want)
		}
	}
}
