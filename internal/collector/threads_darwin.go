package collector

// threadCounts is nil on macOS: gopsutil reads each process's threads directly there.
func threadCounts() map[int32]int32 { return nil }
