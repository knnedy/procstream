//go:build !linux

package collector

import (
	"context"

	"github.com/shirou/gopsutil/v4/disk"
)

// diskBytes is each disk's read and written bytes, from the OS's own counters.
func diskBytes(ctx context.Context) (map[string][2]uint64, error) {
	io, err := disk.IOCountersWithContext(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string][2]uint64, len(io))
	for n, c := range io {
		out[n] = [2]uint64{c.ReadBytes, c.WriteBytes}
	}
	return out, nil
}
