package tui

import (
	"math"
	"slices"
	"time"

	"github.com/knnedy/procstream/internal/engine"
	"github.com/knnedy/procstream/internal/metric"
)

// chartValue is the number a chart plots, as one value per sample: in plus out for rates.
func chartValue(chart int, s engine.SystemSample) (float64, bool) {
	sum := func(a, b metric.Value) (float64, bool) {
		x, ok1 := a.Get()
		y, ok2 := b.Get()
		return x + y, ok1 && ok2
	}
	switch chart {
	case chartMem:
		return share(s.MemUsed, s.MemTotal).Get()
	case chartNet:
		return sum(s.NetRx, s.NetTx)
	case chartDisk:
		return sum(s.DiskRead, s.DiskWrite)
	}
	return s.CPU.Get()
}

// spikes finds the moments the chart's metric rose well above its usual level: runs of
// samples over a threshold, each reported where it got bad (90% of its top, 2 s in).
func spikes(all []engine.SystemSample, chart int, procEvery time.Duration) []time.Time {
	var vals []float64
	for _, s := range all {
		v, ok := chartValue(chart, s)
		if !ok {
			v = math.NaN()
		}
		vals = append(vals, v)
	}
	sorted := slices.DeleteFunc(slices.Clone(vals), math.IsNaN)
	if len(sorted) < 10 {
		return nil
	}
	slices.Sort(sorted)
	base, top := sorted[len(sorted)/2], sorted[len(sorted)-1]
	limit := base + max(0.25*(top-base), 0.15) // shares: at least 15 points over usual
	if chart == chartNet || chart == chartDisk {
		floor := float64(netFloor)
		if chart == chartDisk {
			floor = diskFloor
		}
		limit = max(base+0.25*(top-base), 2*base, floor) // rates: double the usual, and real traffic
	}
	var out []time.Time
	for i := 0; i < len(vals); {
		if !(vals[i] >= limit) {
			i++
			continue
		}
		j, peak := i, vals[i]
		for gap := 0; j+1 < len(vals) && gap <= 3; j++ { // a dip of 3 s does not split a spike
			if vals[j+1] >= limit {
				gap, peak = 0, max(peak, vals[j+1])
			} else {
				gap++
			}
		}
		for k := i; k <= j; k++ {
			if vals[k] >= 0.9*peak {
				for k < j && all[k].At.Sub(all[i].At) < procEvery { // let a process sample catch up
					k++
				}
				out = append(out, all[k].At)
				break
			}
		}
		i = j + 1
	}
	return out
}

// jumpSpike moves the cursor to the next (dir 1) or previous (-1) spike; from live, to
// the latest one.
func (m *Model) jumpSpike(dir int) {
	live := m.eng.LatestSystem().At
	sp := spikes(m.eng.SystemHistory(live.Add(-m.historySpan()), live), m.chart, m.procEvery())
	if len(sp) == 0 {
		m.say("no " + spikeName(m.chart) + " spikes in the last " + span(m.historySpan()))
		return
	}
	if !m.rw.on {
		m.rewindTo(sp[len(sp)-1])
		return
	}
	if dir > 0 {
		for _, t := range sp {
			if t.After(m.rw.at) {
				m.rewindTo(t)
				return
			}
		}
		m.say("no later spike")
		return
	}
	for i := len(sp) - 1; i >= 0; i-- {
		if sp[i].Before(m.rw.at) {
			m.rewindTo(sp[i])
			return
		}
	}
	m.say("no earlier spike")
}

func spikeName(chart int) string {
	return [...]string{"CPU", "memory", "network", "disk"}[chart]
}
