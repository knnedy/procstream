package tui

import (
	"strings"
	"testing"

	"github.com/knnedy/procstream/internal/collector"
	"github.com/knnedy/procstream/internal/engine"
	"github.com/knnedy/procstream/internal/metric"
)

func TestFilterTerms(t *testing.T) {
	ps := []engine.ProcSample{
		{Key: collector.Key{PID: 10}, Name: "chrome", User: "dev", Cmd: "/opt/chrome --renderer", CPU: metric.Of(60), RSS: 2 << 30, Threads: 30, State: collector.StateRunning},
		{Key: collector.Key{PID: 11}, Name: "sshd", User: "root", Cmd: "sshd -D", CPU: metric.Of(0.1), RSS: 8 << 20, Threads: 1, State: collector.StateSleeping},
		{Key: collector.Key{PID: 12}, Name: "defunct", User: "dev", CPU: metric.Unavailable("warming up"), RSS: 0, State: collector.StateZombie},
	}
	cases := map[string]string{
		"":                "chrome sshd defunct",
		"CHROME":          "chrome",
		"cpu>50":          "chrome", // a process with no CPU value never passes a number test
		"cpu<=0.1":        "sshd",
		"mem>1G":          "chrome",
		"mem<10":          "sshd defunct", // bare means MiB
		"mem>=1.5gib":     "chrome",
		"thr>10":          "chrome",
		"user:root":       "sshd",
		"pid:10,12":       "chrome defunct",
		"state:zombie":    "defunct",
		"state:s":         "sshd",
		"cmd:renderer":    "chrome",
		"!user:root":      "chrome defunct",
		"dev !cpu>50":     "defunct",
		"user:dev mem>1g": "chrome",
		"!":               "chrome sshd defunct",
	}
	for q, want := range cases {
		f := parseFilter(q)
		var got []string
		for _, p := range ps {
			if f.match(p) {
				got = append(got, p.Name)
			}
		}
		if strings.Join(got, " ") != want || len(f.bad) > 0 {
			t.Errorf("%q matched %q (bad %v), want %q", q, got, f.bad, want)
		}
	}
	for _, q := range []string{"cpu>abc", "mem>lots", "pid:x", "size>1", "user:"} {
		if f := parseFilter(q); len(f.bad) != 1 {
			t.Errorf("%q should not be understood, got bad=%v", q, f.bad)
		}
	}
}

func TestFilterSaysWhatItDidNotUnderstand(t *testing.T) {
	m := tableModel(sample)
	press(m, "/")
	if !strings.Contains(content(m), "try  cpu>50") {
		t.Fatal("an empty filter shows the syntax")
	}
	press(m, "c", "p", "u", ">", "x", "enter")
	if !strings.Contains(content(m), "not understood: cpu>x") {
		t.Fatal("a term that does not parse is pointed out")
	}
}
