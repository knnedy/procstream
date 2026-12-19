package tui

import (
	"strconv"
	"strings"

	"github.com/knnedy/procstream/internal/engine"
)

// filter is the parsed filter text: every term must match. bad holds terms that did not
// parse, so the title can point at them instead of silently matching text.
type filter struct {
	terms []func(engine.ProcSample) bool
	bad   []string
}

// parseFilter reads "chrome cpu>50 mem>1G user:root pid:12,13 state:zombie !name:code".
func parseFilter(s string) filter {
	var f filter
	for _, word := range strings.Fields(s) {
		if word == "!" {
			continue // a negation still being typed
		}
		t, ok := parseTerm(word)
		if !ok {
			f.bad = append(f.bad, word)
			continue
		}
		f.terms = append(f.terms, t)
	}
	return f
}

func (f filter) match(p engine.ProcSample) bool {
	for _, t := range f.terms {
		if !t(p) {
			return false
		}
	}
	return true
}

func parseTerm(word string) (func(engine.ProcSample) bool, bool) {
	if neg, ok := strings.CutPrefix(word, "!"); ok && neg != "" {
		t, ok := parseTerm(neg)
		if !ok {
			return nil, false
		}
		return func(p engine.ProcSample) bool { return !t(p) }, true
	}
	lower := strings.ToLower(word)
	if field, val, ok := strings.Cut(lower, ":"); ok && val != "" {
		switch field {
		case "user":
			return func(p engine.ProcSample) bool { return strings.EqualFold(p.User, val) }, true
		case "name":
			return func(p engine.ProcSample) bool { return strings.Contains(strings.ToLower(p.Name), val) }, true
		case "cmd":
			return func(p engine.ProcSample) bool { return strings.Contains(strings.ToLower(p.Cmd), val) }, true
		case "service", "svc":
			return func(p engine.ProcSample) bool { return strings.Contains(strings.ToLower(p.Service), val) }, true
		case "container", "ctr":
			if val == "any" || val == "*" {
				return func(p engine.ProcSample) bool { return p.Container != "" }, true
			}
			return func(p engine.ProcSample) bool { return strings.Contains(strings.ToLower(p.Container), val) }, true
		case "state":
			return func(p engine.ProcSample) bool { return strings.HasPrefix(p.State.String(), val) }, true
		case "pid":
			pids := map[int32]bool{}
			for _, s := range strings.Split(val, ",") {
				n, err := strconv.ParseInt(s, 10, 32)
				if err != nil {
					return nil, false
				}
				pids[int32(n)] = true
			}
			return func(p engine.ProcSample) bool { return pids[p.Key.PID] }, true
		}
	}
	for _, op := range []string{">=", "<=", ">", "<", "="} { // longest first
		field, val, ok := strings.Cut(lower, op)
		if !ok {
			continue
		}
		var get func(engine.ProcSample) (float64, bool)
		var n float64
		var err error
		switch field {
		case "cpu":
			get = func(p engine.ProcSample) (float64, bool) { return p.CPU.Get() }
			n, err = strconv.ParseFloat(strings.TrimSuffix(val, "%"), 64)
		case "mem":
			get = func(p engine.ProcSample) (float64, bool) { return float64(p.RSS), true }
			n, err = parseSize(val)
		case "thr":
			get = func(p engine.ProcSample) (float64, bool) { return float64(p.Threads), true }
			n, err = strconv.ParseFloat(val, 64)
		default:
			return nil, false
		}
		if err != nil {
			return nil, false
		}
		cmp := map[string]func(a float64) bool{
			">=": func(a float64) bool { return a >= n }, "<=": func(a float64) bool { return a <= n },
			">": func(a float64) bool { return a > n }, "<": func(a float64) bool { return a < n },
			"=": func(a float64) bool { return a == n },
		}[op]
		return func(p engine.ProcSample) bool { v, ok := get(p); return ok && cmp(v) }, true
	}
	if strings.ContainsAny(word, "<>=") || strings.HasSuffix(lower, ":") {
		return nil, false // looks like a query but is not one we know
	}
	return func(p engine.ProcSample) bool {
		return strings.Contains(strings.ToLower(p.Name), lower) ||
			strings.Contains(strings.ToLower(p.Cmd), lower) ||
			strings.Contains(strings.ToLower(p.User), lower)
	}, true
}

// parseSize reads "1G", "512m", "1.5GiB", "300" (MiB when bare) as bytes, base 1024.
func parseSize(s string) (float64, error) {
	s = strings.TrimSuffix(strings.TrimSuffix(s, "ib"), "b")
	mult := float64(1 << 20)
	if s != "" {
		switch s[len(s)-1] {
		case 'k':
			mult, s = 1<<10, s[:len(s)-1]
		case 'm':
			mult, s = 1<<20, s[:len(s)-1]
		case 'g':
			mult, s = 1<<30, s[:len(s)-1]
		case 't':
			mult, s = 1<<40, s[:len(s)-1]
		}
	}
	n, err := strconv.ParseFloat(s, 64)
	return n * mult, err
}
