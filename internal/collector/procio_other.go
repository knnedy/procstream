//go:build !linux && !windows

package collector

import (
	"context"
	"runtime"

	"github.com/knnedy/procstream/internal/metric"
	"github.com/shirou/gopsutil/v4/process"
)

var noProcIO = metric.Unavailable("per-process disk I/O is not readable on " + runtime.GOOS)

func procIO(context.Context, *process.Process) (metric.Value, metric.Value) {
	return noProcIO, noProcIO
}
