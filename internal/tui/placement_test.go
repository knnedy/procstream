package tui

import (
	"strings"
	"testing"

	"github.com/knnedy/procstream/internal/collector"
	"github.com/knnedy/procstream/internal/engine"
)

func TestServiceAndContainerFilterDetailsAndKill(t *testing.T) {
	nginx := engine.ProcSample{Key: collector.Key{PID: 80, Start: 1}, Name: "nginx", User: "dev", Service: "nginx"}
	web := engine.ProcSample{Key: collector.Key{PID: 90, Start: 1}, Name: "node", User: "dev", Container: "docker 3f2a9c1b12ab"}
	plain := engine.ProcSample{Key: collector.Key{PID: 99, Start: 1}, Name: "vim", User: "dev"}
	for q, want := range map[string]string{"svc:ngi": "nginx", "container:any": "node", "ctr:3f2a": "node", "!container:any svc:nginx": "nginx"} {
		f := parseFilter(q)
		var got []string
		for _, p := range []engine.ProcSample{nginx, web, plain} {
			if f.match(p) {
				got = append(got, p.Name)
			}
		}
		if strings.Join(got, ",") != want {
			t.Errorf("%q matched %v, want %s", q, got, want)
		}
	}
	m := testModel()
	facts := m.detailFacts(procRow(nginx, "dev"), engine.ProcSnapshot{}, t0)
	facts = append(facts, m.detailFacts(procRow(web, "dev"), engine.ProcSnapshot{}, t0)...)
	var all []string
	for _, f := range facts {
		all = append(all, f[0]+" "+f[1])
	}
	joined := strings.Join(all, "|")
	if !strings.Contains(joined, "service nginx (system)") || !strings.Contains(joined, "container docker 3f2a9c1b12ab") {
		t.Errorf("details: %s", joined)
	}
	lines := m.targetLines(&killState{targets: []engine.ProcSample{nginx}}, "kill")
	var b strings.Builder
	for _, l := range lines {
		b.WriteString(text(l) + "\n")
	}
	if !strings.Contains(b.String(), "may restart it.\nsystemctl stop nginx keeps it down.") {
		t.Errorf("kill note missing:\n%s", b.String())
	}
}
