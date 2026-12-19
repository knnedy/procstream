package collector

import (
	"context"
	"os"
	"strconv"
	"strings"
)

// diskBytes reads each block device's read and written bytes from /proc/diskstats. gopsutil
// also looks up every disk's udev label and serial each call, which cost most of a sample.
func diskBytes(context.Context) (map[string][2]uint64, error) {
	b, err := os.ReadFile("/proc/diskstats")
	if err != nil {
		return nil, err
	}
	return parseDiskstats(string(b)), nil
}

// parseDiskstats: field 3 is the name, 6 and 10 are sectors read and written; diskstats
// sectors are always 512 bytes, whatever the device's own sector size.
func parseDiskstats(s string) map[string][2]uint64 {
	out := map[string][2]uint64{}
	for _, line := range strings.Split(s, "\n") {
		f := strings.Fields(line)
		if len(f) < 10 {
			continue
		}
		r, err1 := strconv.ParseUint(f[5], 10, 64)
		w, err2 := strconv.ParseUint(f[9], 10, 64)
		if err1 == nil && err2 == nil {
			out[f[2]] = [2]uint64{r * 512, w * 512}
		}
	}
	return out
}
