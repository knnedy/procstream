package settings

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestMergeLoadReset(t *testing.T) {
	f := File(filepath.Join(t.TempDir(), "procstream", "settings.json"))
	if got, err := f.Load(); err != nil || len(got) != 0 {
		t.Fatalf("no file yet: %v %v", got, err)
	}
	for _, c := range []map[string]string{{"theme": "light", "sort": "mem"}, {"sort": "disk"}} {
		if err := f.Merge(c); err != nil {
			t.Fatal(err)
		}
	}
	if got, _ := f.Load(); got["theme"] != "light" || got["sort"] != "disk" || len(got) != 2 {
		t.Errorf("a later change keeps the rest: %v", got)
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(string(f)), ".settings-*")); len(left) > 0 {
		t.Errorf("temporary files left: %v", left)
	}
	if had, err := f.Reset(); !had || err != nil {
		t.Errorf("reset: %v %v", had, err)
	}
	if had, err := f.Reset(); had || err != nil {
		t.Errorf("reset with no file: %v %v", had, err)
	}
}

func TestDamagedFileIsNeverOverwritten(t *testing.T) {
	f := File(filepath.Join(t.TempDir(), "settings.json"))
	os.WriteFile(string(f), []byte(`{"theme": "li`), 0o644)
	if _, err := f.Load(); !errors.Is(err, ErrDamaged) {
		t.Errorf("load: %v", err)
	}
	if err := f.Merge(map[string]string{"sort": "mem"}); !errors.Is(err, ErrDamaged) {
		t.Errorf("merge: %v", err)
	}
	if b, _ := os.ReadFile(string(f)); string(b) != `{"theme": "li` {
		t.Errorf("the file changed: %s", b)
	}
	os.WriteFile(string(f), []byte(`{"no-mouse": true, "history": "1h"}`), 0o644)
	if got, err := f.Load(); err != nil || got["no-mouse"] != "true" || got["history"] != "1h" {
		t.Errorf("hand-written values: %v %v", got, err)
	}
	if got, err := File("").Load(); err != nil || len(got) != 0 {
		t.Errorf("no home: %v %v", got, err)
	}
}
