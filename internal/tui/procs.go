package tui

import (
	"math"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/knnedy/procstream/internal/collector"
	"github.com/knnedy/procstream/internal/engine"
	"github.com/knnedy/procstream/internal/theme"
)

// sortCol is a column the table can sort by; s cycles through them in this order.
type sortCol int

const (
	byCPU sortCol = iota
	byMem
	byPID
	byName
	byUser
	byThreads
	byDisk
	byGrowth // leak watch: steadiest memory growth first
	numSortCols
)

func (s sortCol) title() string {
	return [...]string{"CPU%", "MEM", "PID", "NAME", "USER", "THR", ioTitle(), "↗MEM"}[s]
}

// ioIsDisk is false on Windows, whose per-process counters add network and device I/O to disk.
var ioIsDisk = runtime.GOOS != "windows"

func ioTitle() string {
	if ioIsDisk {
		return "DISK/s"
	}
	return "I/O/s"
}

func ioLabel() string {
	if ioIsDisk {
		return "disk"
	}
	return "i/o"
}

// descByDefault: numbers sort biggest first, text A to Z.
func (s sortCol) descByDefault() bool {
	return s == byCPU || s == byMem || s == byThreads || s == byDisk || s == byGrowth
}

// view is how the user has arranged the table.
type view struct {
	group    bool // one row per app name (default)
	tree     bool // parent/child tree; overrides grouping
	sort     sortCol
	desc     bool
	filter   string
	expanded map[string]bool           // group ids opened with enter
	me       string                    // current user, for the "other user" colour
	growth   map[collector.Key]float64 // leak watch: bytes per 10 min for steady growers
	glyph    theme.Glyphs
}

// row is one line of the table: a process, or a group of processes sharing a name.
type row struct {
	id       string // stable across refreshes: "p:pid:start" or "g:name"
	key      collector.Key
	group    bool
	open     bool // group expanded
	name     string
	count    int
	members  []engine.ProcSample
	cpu      float64 // NaN when no member has a CPU value yet
	disk     float64 // bytes per second read plus written; NaN when no member has one
	rss      uint64
	threads  int32
	user     string
	risky    bool // root or another user's: kill needs a typed "yes"
	cmd      string
	prefix   string // tree branch glyphs before the name
	depth    int
	exited   bool
	exitedAt time.Time // when a followed process exited, for its obituary
}

func procID(k collector.Key) string {
	return "p:" + strconv.Itoa(int(k.PID)) + ":" + strconv.FormatInt(k.Start, 10)
}

func procRow(p engine.ProcSample, me string) row {
	cpu, disk := math.NaN(), math.NaN()
	if v, ok := p.CPU.Get(); ok {
		cpu = v
	}
	if v, ok := p.Disk().Get(); ok {
		disk = v
	}
	return row{disk: disk,
		id: procID(p.Key), key: p.Key, name: p.Name, count: 1, members: []engine.ProcSample{p},
		cpu: cpu, rss: p.RSS, threads: p.Threads, user: p.User, cmd: p.Cmd,
		risky: p.UID == 0 || (p.User != "" && p.User != me),
	}
}

func groupRow(name string, ps []engine.ProcSample, me string) row {
	r := row{id: "g:" + name, group: true, name: name, count: len(ps), members: ps, cpu: math.NaN(), disk: math.NaN()}
	users := map[string]bool{}
	for _, p := range ps {
		if v, ok := p.CPU.Get(); ok {
			r.cpu = nz(r.cpu) + v
		}
		if v, ok := p.Disk().Get(); ok {
			r.disk = nz(r.disk) + v
		}
		r.rss += p.RSS
		r.threads += p.Threads
		users[p.User] = true
		if p.UID == 0 || (p.User != "" && p.User != me) {
			r.risky = true
		}
	}
	if len(users) == 1 {
		r.user = ps[0].User
	} else {
		r.user = strconv.Itoa(len(users)) + " users"
	}
	r.cmd = strconv.Itoa(len(ps)) + " processes"
	return r
}

func nz(v float64) float64 {
	if math.IsNaN(v) {
		return 0
	}
	return v
}

// matches reports whether p passes the filter text (see parseFilter).
func matches(p engine.ProcSample, f string) bool { return parseFilter(f).match(p) }

// growthOf is a row's leak-watch growth (a group sums its members), 0 when steady.
func (v view) growthOf(r row) float64 {
	g := 0.0
	for _, p := range r.members {
		g += v.growth[p.Key]
	}
	return g
}

// less orders rows by the view's sort; ties fall back to CPU, then PID, so order is stable.
func (v view) less(a, b row) bool {
	cmp := 0
	switch v.sort {
	case byCPU:
		cmp = compareF(a.cpu, b.cpu)
	case byMem:
		cmp = compareU(a.rss, b.rss)
	case byPID:
		cmp = int(a.key.PID) - int(b.key.PID)
	case byName:
		cmp = strings.Compare(strings.ToLower(a.name), strings.ToLower(b.name))
	case byUser:
		cmp = strings.Compare(a.user, b.user)
	case byThreads:
		cmp = int(a.threads) - int(b.threads)
	case byDisk:
		cmp = compareF(a.disk, b.disk)
	case byGrowth:
		cmp = compareF(v.growthOf(a), v.growthOf(b))
	}
	if cmp == 0 {
		if c := compareF(a.cpu, b.cpu); c != 0 {
			return c > 0
		}
		return a.id < b.id
	}
	if v.desc {
		return cmp > 0
	}
	return cmp < 0
}

// compareF orders NaN (no value yet) below every number.
func compareF(a, b float64) int {
	switch {
	case math.IsNaN(a) && math.IsNaN(b):
		return 0
	case math.IsNaN(a):
		return -1
	case math.IsNaN(b):
		return 1
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

func compareU(a, b uint64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// buildRows turns a snapshot into table rows for the view.
func buildRows(procs []engine.ProcSample, v view) []row {
	var kept []engine.ProcSample
	flt := parseFilter(v.filter) // parsed once per refresh, not per process
	for _, p := range procs {
		if flt.match(p) {
			kept = append(kept, p)
		}
	}
	switch {
	case v.tree:
		return treeRows(kept, v)
	case v.group:
		return groupedRows(kept, v)
	}
	rows := make([]row, len(kept))
	for i, p := range kept {
		rows[i] = procRow(p, v.me)
	}
	sort.SliceStable(rows, func(i, j int) bool { return v.less(rows[i], rows[j]) })
	return rows
}

func groupedRows(procs []engine.ProcSample, v view) []row {
	byName := map[string][]engine.ProcSample{}
	var names []string
	for _, p := range procs {
		if _, ok := byName[p.Name]; !ok {
			names = append(names, p.Name)
		}
		byName[p.Name] = append(byName[p.Name], p)
	}
	top := make([]row, 0, len(names))
	for _, n := range names {
		if ps := byName[n]; len(ps) == 1 {
			top = append(top, procRow(ps[0], v.me)) // a group of one is just the process
		} else {
			top = append(top, groupRow(n, ps, v.me))
		}
	}
	sort.SliceStable(top, func(i, j int) bool { return v.less(top[i], top[j]) })
	var out []row
	for _, r := range top {
		if r.group && v.expanded[r.id] {
			r.open = true
			out = append(out, r)
			kids := make([]row, len(r.members))
			for i, p := range r.members {
				kids[i] = procRow(p, v.me)
				kids[i].depth = 1
			}
			sort.SliceStable(kids, func(i, j int) bool { return v.less(kids[i], kids[j]) })
			for i := range kids {
				kids[i].prefix = v.branch(i == len(kids)-1)
			}
			out = append(out, kids...)
			continue
		}
		out = append(out, r)
	}
	return out
}

func (v view) branch(last bool) string {
	if last {
		return v.glyph.TreeLast + " "
	}
	return v.glyph.TreeMid + " "
}

// treeRows nests processes under their parents. A process whose parent is hidden
// (filtered out or not visible to us) becomes a root, so nothing disappears.
func treeRows(procs []engine.ProcSample, v view) []row {
	present := map[int32]engine.ProcSample{}
	for _, p := range procs {
		present[p.Key.PID] = p
	}
	kids := map[int32][]row{}
	var roots []row
	for _, p := range procs {
		r := procRow(p, v.me)
		parent, ok := present[p.PPID]
		// A "parent" that started after the child is a reused PID, not the real parent.
		if !ok || p.PPID == p.Key.PID || parent.Key.Start > p.Key.Start {
			roots = append(roots, r)
			continue
		}
		kids[p.PPID] = append(kids[p.PPID], r)
	}
	var out []row
	var walk func(rs []row, depth int, lead string)
	walk = func(rs []row, depth int, lead string) {
		sort.SliceStable(rs, func(i, j int) bool { return v.less(rs[i], rs[j]) })
		for i, r := range rs {
			last := i == len(rs)-1
			r.depth = depth
			if depth > 0 {
				r.prefix = lead + v.branch(last)
			}
			out = append(out, r)
			next := lead
			if depth > 0 {
				if last {
					next += "  "
				} else {
					next += v.glyph.TreePipe + " "
				}
			}
			walk(kids[r.key.PID], depth+1, next)
		}
	}
	walk(roots, 0, "")
	return out
}
