package tui

import (
	"fmt"
	"time"

	"github.com/knnedy/procstream/internal/engine"
	"github.com/knnedy/procstream/internal/tui/draw"
)

// toggleFollow follows the selected row, or stops following.
func (m *Model) toggleFollow() {
	t := &m.tbl
	if t.follow != "" {
		m.stopFollow("")
		return
	}
	if i := m.selIndex(); i >= 0 {
		t.follow, t.followLast, t.picked = t.rows[i].id, nil, true
		m.say("following " + t.rows[i].name + ": it stays on top; f or esc stops")
	}
}

func (m *Model) stopFollow(why string) {
	t := &m.tbl
	if t.follow == "" {
		return
	}
	t.follow, t.followLast, t.viewMoved = "", nil, true
	if why != "" {
		m.say(why)
	}
}

// pinFollowed puts the followed row, with its open children, first. A filter never hides
// it; once it exits, its last copy stays, marked with when it exited and its peak.
func (m *Model) pinFollowed(procs []engine.ProcSample, rows []row, now time.Time) []row {
	t := &m.tbl
	if t.follow == "" {
		return rows
	}
	block, rest := cutBlock(rows, t.follow)
	if block == nil && t.v.filter != "" {
		v := t.v
		v.filter = ""
		block, _ = cutBlock(buildRows(procs, v), t.follow)
	}
	switch {
	case block != nil:
		last := block[0]
		t.followLast = &last
	case m.mo.rewind || t.followLast == nil:
		return rows // in the past it may not exist yet; that is not an exit
	default:
		if !t.followLast.exited {
			m.markExited(t.followLast, now)
		}
		block = []row{*t.followLast}
	}
	return append(block, rest...)
}

// cutBlock removes the row with id and the rows nested under it, returning both parts.
func cutBlock(rows []row, id string) (block, rest []row) {
	i := indexOf(rows, id)
	if i < 0 {
		return nil, rows
	}
	j := i + 1
	for j < len(rows) && rows[j].depth > rows[i].depth {
		j++
	}
	block = append([]row(nil), rows[i:j]...)
	rest = append(append([]row(nil), rows[:i]...), rows[j:]...)
	return block, rest
}

// markExited turns the followed row's last copy into its obituary: when, and its peak.
func (m *Model) markExited(r *row, now time.Time) {
	r.exited, r.exitedAt, r.cpu, r.open = true, now, 0, false
	peak := "peak " + draw.Bytes(float64(r.rss))
	if !r.group {
		live := m.eng.LatestSystem().At
		for _, e := range m.eng.Events(live.Add(-m.historySpan()), live) {
			if e.Kind == engine.Exited && e.Key == r.key {
				r.exitedAt = e.At
			}
		}
		if cpu, rss, ok := m.eng.Peak(r.key); ok {
			peak = fmt.Sprintf("peak %s %s %.0f%%", draw.Bytes(float64(rss)), m.th.Glyph.Dot, cpu)
		}
	}
	r.cmd = peak
}
