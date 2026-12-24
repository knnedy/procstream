package tui

import (
	"fmt"
	"slices"
	"strings"
)

var (
	sortSaved  = [numSortCols]string{"cpu", "mem", "pid", "name", "user", "threads", "disk", "growth"}
	chartSaved = [...]string{"cpu", "memory", "network", "disk"}
	viewValues = map[string][]string{ // what each remembered view choice can be
		"sort": sortSaved[:], "order": {"asc", "desc"}, "list": {"apps", "all", "tree"}, "chart": chartSaved[:],
	}
)

// CheckView reports a remembered view value that no longer means anything; other names pass.
func CheckView(name, value string) error {
	if ok, known := viewValues[name]; known && !slices.Contains(ok, value) {
		return fmt.Errorf("%s %q: use %s", name, value, strings.Join(ok, ", "))
	}
	return nil
}

// viewNow is the choices made with keys, by the names they are remembered under.
func (m *Model) viewNow() map[string]string {
	v := m.tbl.v
	order, list := "asc", "all"
	if v.desc {
		order = "desc"
	}
	if v.tree {
		list = "tree"
	} else if v.group {
		list = "apps"
	}
	return map[string]string{"sort": sortSaved[v.sort], "order": order, "list": list, "chart": chartSaved[m.chart]}
}

// useView starts with the remembered choices.
func (m *Model) useView(saved map[string]string) {
	t := &m.tbl
	if i := slices.Index(sortSaved[:], saved["sort"]); i >= 0 {
		t.v.sort = sortCol(i)
		t.v.desc = t.v.sort.descByDefault()
	}
	if o := saved["order"]; o != "" {
		t.v.desc = o == "desc"
	}
	if l := saved["list"]; l != "" {
		t.v.group, t.v.tree = l != "all", l == "tree"
	}
	if i := slices.Index(chartSaved[:], saved["chart"]); i >= 0 {
		m.chart = i
	}
}

// viewChanges is what the user changed since the start, for remembering. A sort carries its
// direction, since one means little without the other.
func (m *Model) viewChanges() map[string]string {
	out := map[string]string{}
	now := m.viewNow()
	for k, v := range now {
		if v != m.startedWith[k] {
			out[k] = v
		}
	}
	if out["sort"] != "" || out["order"] != "" {
		out["sort"], out["order"] = now["sort"], now["order"]
	}
	return out
}

// SavedSort is how a --sort name is remembered, with the direction it starts in.
func SavedSort(name string) (sort, order string) {
	c := sortNames[strings.ToLower(name)]
	if c.descByDefault() {
		return sortSaved[c], "desc"
	}
	return sortSaved[c], "asc"
}
