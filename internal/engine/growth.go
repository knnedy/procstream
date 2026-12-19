package engine

import (
	"time"

	"github.com/knnedy/procstream/internal/collector"
)

// Leak watch: a process whose memory rose steadily across the last minutes.
const (
	growthWindow  = 10 * time.Minute
	growthMinSpan = 5 * time.Minute // watched at least this long
	growthMin     = 64 << 20        // grew at least this much
	growthEvery   = 10 * time.Second
)

// Growth returns, for processes alive at the snapshot in effect at at whose memory grew
// steadily over the last 10 minutes, the growth in bytes per 10 minutes.
func (e *Engine) Growth(at time.Time) map[collector.Key]float64 {
	e.growthMu.Lock()
	defer e.growthMu.Unlock()
	if e.growth != nil && !at.Before(e.growthAt) && at.Sub(e.growthAt) < growthEvery {
		return e.growth
	}
	e.mu.RLock()
	g := e.hist.growth(at)
	e.mu.RUnlock()
	e.growth, e.growthAt = g, at
	return g
}

type rssPoint struct {
	at  time.Time
	rss float64
}

func (h *history) growth(at time.Time) map[collector.Key]float64 {
	end := h.snapIndexAt(at)
	if end < 0 {
		return map[collector.Key]float64{}
	}
	start := max(0, h.snapIndexAt(at.Add(-growthWindow)))
	n := end - start + 1
	latest := h.snaps.at(end).rows
	series := make(map[uint32][]rssPoint, len(latest))
	for _, r := range latest { // only processes alive now can be flagged
		series[r.id] = make([]rssPoint, 0, n)
	}
	for i := start; i <= end; i++ {
		st := h.snaps.at(i)
		if st.at.Before(at.Add(-growthWindow)) {
			continue
		}
		for _, r := range st.rows {
			if pts, ok := series[r.id]; ok {
				series[r.id] = append(pts, rssPoint{st.at, float64(r.rssKiB) * 1024})
			}
		}
	}
	out := map[collector.Key]float64{}
	for _, r := range latest {
		if g, ok := steadyGrowth(series[r.id]); ok {
			out[h.info[r.id].key] = g
		}
	}
	return out
}

// steadyGrowth says whether pts rose steadily: long enough, by enough, in every third of
// the span (a single jump is not a leak), and still near its top at the end.
func steadyGrowth(pts []rssPoint) (float64, bool) {
	if len(pts) < 6 {
		return 0, false
	}
	first, last := pts[0], pts[len(pts)-1]
	span := last.at.Sub(first.at)
	total := last.rss - first.rss
	if span < growthMinSpan || total < growthMin {
		return 0, false
	}
	at := func(frac float64) float64 { // the value at a fraction of the span
		t := first.at.Add(time.Duration(float64(span) * frac))
		v := first.rss
		for _, p := range pts {
			if p.at.After(t) {
				break
			}
			v = p.rss
		}
		return v
	}
	top := 0.0
	for _, p := range pts {
		top = max(top, p.rss)
	}
	a, b := at(1.0/3), at(2.0/3)
	steady := a-first.rss >= 0.15*total && b-a >= 0.15*total && last.rss-b >= 0.15*total
	if !steady || last.rss < top-0.1*total {
		return 0, false
	}
	return total / span.Seconds() * growthWindow.Seconds(), true
}
