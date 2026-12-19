package collector

import (
	"context"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/knnedy/procstream/internal/metric"
)

var pmsetLine = regexp.MustCompile(`(\d+)%;\s*([^;]+);\s*(?:(\d+):(\d+) remaining)?`)

// readBattery asks pmset, which every Mac has; no battery (a desktop Mac) means none.
func readBattery(ctx context.Context) *Battery {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "pmset", "-g", "batt").Output()
	if err != nil {
		return nil
	}
	return parsePmset(string(out))
}

func parsePmset(out string) *Battery {
	if !strings.Contains(out, "InternalBattery") {
		return nil
	}
	m := pmsetLine.FindStringSubmatch(out)
	if m == nil {
		return nil
	}
	pct, _ := strconv.ParseFloat(m[1], 64)
	b := &Battery{Percent: pct, Watts: metric.Unavailable("not reported on macOS"), Left: metric.Unavailable("estimating")}
	switch strings.TrimSpace(m[2]) {
	case "charging":
		b.State = Charging
	case "discharging":
		b.State = Discharging
	case "charged":
		b.State = Full
	case "AC attached", "finishing charge":
		b.State = NotCharging
	}
	if m[3] != "" {
		h, _ := strconv.Atoi(m[3])
		mi, _ := strconv.Atoi(m[4])
		b.Left = metric.Of(float64(h*3600 + mi*60))
	}
	return b
}
