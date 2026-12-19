package procctl

import (
	"slices"
	"testing"

	"github.com/knnedy/procstream/internal/collector"
)

func TestTreeFollowsRealChildrenOnly(t *testing.T) {
	k := func(pid int32, start int64) collector.Key { return collector.Key{PID: pid, Start: start} }
	procs := []Target{
		{Key: k(10, 100), PPID: 1},
		{Key: k(11, 110), PPID: 10},
		{Key: k(12, 120), PPID: 11},
		{Key: k(13, 50), PPID: 10}, // older than 10: its real parent died and 10 was reused
		{Key: k(14, 140), PPID: 1}, // sibling, not a child
	}
	got := Tree(procs, k(10, 100))
	want := []collector.Key{k(10, 100), k(11, 110), k(12, 120)}
	if !slices.Equal(got, want) {
		t.Fatalf("Tree = %v, want %v", got, want)
	}
}
