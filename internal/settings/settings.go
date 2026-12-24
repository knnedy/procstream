// Package settings keeps the user's choices in one small JSON file of names and values.
package settings

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
)

// ErrDamaged says the file is not JSON; it is never overwritten, only reset.
var ErrDamaged = errors.New("the settings file is damaged; procstream --reset starts it afresh")

// File is where the settings live; the empty File keeps nothing.
type File string

// Default is the settings file in the user's config folder, or none when there is no home.
func Default() File {
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return File(filepath.Join(dir, "procstream", "settings.json"))
}

// Load reads the settings; no file is no settings, not an error.
func (f File) Load() (map[string]string, error) {
	out := map[string]string{}
	if f == "" {
		return out, nil
	}
	b, err := os.ReadFile(string(f))
	if errors.Is(err, fs.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return out, fmt.Errorf("the settings file cannot be read: %w", err)
	}
	var raw map[string]any // hand-written true or 2 is as good as "true" or "2"
	if json.Unmarshal(b, &raw) != nil {
		return out, ErrDamaged
	}
	for k, v := range raw {
		out[k] = fmt.Sprint(v)
	}
	return out, nil
}

// Merge adds changes to what the file holds now, so two running copies keep each other's.
// The file is replaced in one step: a crash leaves the old one whole.
func (f File) Merge(changes map[string]string) error {
	if f == "" {
		return errors.New("no config folder to keep settings in")
	}
	all, err := f.Load()
	if err != nil {
		return err
	}
	maps.Copy(all, changes)
	b, err := json.MarshalIndent(all, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(string(f))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".settings-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(append(b, '\n'))
	if err := errors.Join(err, tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), string(f))
}

// Reset deletes the file; it reports whether there was one.
func (f File) Reset() (bool, error) {
	if f == "" {
		return false, nil
	}
	err := os.Remove(string(f))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

// Borrowed reports a file in another user's home, as under sudo with HOME kept: writing it
// as root would lock its owner out.
func (f File) Borrowed() bool {
	if os.Geteuid() != 0 || os.Getenv("SUDO_USER") == "" {
		return false
	}
	return !strings.HasPrefix(string(f), "/root/") && !strings.HasPrefix(string(f), "/var/root/")
}
