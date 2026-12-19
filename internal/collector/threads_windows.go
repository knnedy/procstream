package collector

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// threadCounts reads every process's thread count from one snapshot. gopsutil's NumThreads
// takes a whole-system snapshot per process, so a scan cost one snapshot per process.
func threadCounts() map[int32]int32 {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil
	}
	defer windows.CloseHandle(snap)
	out := map[int32]int32{}
	var e windows.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		out[int32(e.ProcessID)] = int32(e.Threads)
	}
	return out
}
