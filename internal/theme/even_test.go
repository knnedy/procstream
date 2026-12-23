package theme

import (
	"math"
	"testing"
)

func TestCPUAreaStepsAreEven(t *testing.T) {
	for _, mode := range []Mode{Dark, Light} {
		th := New(mode, TrueColor, true)
		const halves = 22 // the chart at 160x48
		for i := 1; i < halves; i++ {
			a, b := toOKLab(th.CPUArea((float64(i)-0.5)/halves)), toOKLab(th.CPUArea((float64(i)+0.5)/halves))
			if d := math.Hypot(math.Hypot(b[0]-a[0], b[1]-a[1]), b[2]-a[2]); d > 0.03 {
				t.Errorf("mode %v: half row %d to %d jumps %.3f", mode, i-1, i, d)
			}
		}
	}
}
