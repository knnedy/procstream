package collector

import (
	"context"

	"github.com/knnedy/procstream/internal/metric"
	"github.com/shirou/gopsutil/v4/process"
)

// procIO is all I/O on Windows (files, network and devices together), as the OS counts it.
func procIO(ctx context.Context, p *process.Process) (metric.Value, metric.Value) {
	io, err := p.IOCountersWithContext(ctx)
	if err != nil {
		no := metric.Unavailable("needs admin for this process")
		return no, no
	}
	return metric.Of(float64(io.ReadBytes)), metric.Of(float64(io.WriteBytes))
}
