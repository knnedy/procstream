package update

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func tarGz(t *testing.T, name string, content []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, f := range []struct {
		name string
		data []byte
	}{{"README.md", []byte("readme")}, {name, content}} {
		if err := tw.WriteHeader(&tar.Header{Name: f.name, Mode: 0o755, Size: int64(len(f.data)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		tw.Write(f.data)
	}
	tw.Close()
	gz.Close()
	return buf.Bytes()
}

// fakeGitHub serves a latest release v0.3.0 for linux/amd64; corrupt breaks its checksum.
func fakeGitHub(t *testing.T, corrupt bool) *httptest.Server {
	t.Helper()
	archive := tarGz(t, "procstream", []byte("NEW BINARY"))
	sum := sha256.Sum256(archive)
	sumHex := hex.EncodeToString(sum[:])
	if corrupt {
		sumHex = strings.Repeat("0", 64)
	}
	name := "procstream_0.3.0_linux_amd64.tar.gz"
	mux := http.NewServeMux()
	var srv *httptest.Server
	mux.HandleFunc("/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"tag_name":"v0.3.0","html_url":"https://example/rel","assets":[
			{"name":"checksums.txt","browser_download_url":"%[1]s/dl/checksums.txt"},
			{"name":"%[2]s","browser_download_url":"%[1]s/dl/%[2]s"}]}`, srv.URL, name)
	})
	mux.HandleFunc("/dl/checksums.txt", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "%s  %s\n", sumHex, name)
	})
	mux.HandleFunc("/dl/"+name, func(w http.ResponseWriter, r *http.Request) { w.Write(archive) })
	srv = httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func newTestUpdater(t *testing.T, srv *httptest.Server, current, answer string) (*Updater, string, *bytes.Buffer) {
	t.Helper()
	exe := filepath.Join(t.TempDir(), "procstream")
	if err := os.WriteFile(exe, []byte("OLD BINARY"), 0o755); err != nil {
		t.Fatal(err)
	}
	out := &bytes.Buffer{}
	return &Updater{
		APIBase: srv.URL, Client: srv.Client(), Current: current, Exe: exe,
		GOOS: "linux", GOARCH: "amd64", In: strings.NewReader(answer), Out: out,
	}, exe, out
}

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestRunInstallsVerifiedRelease(t *testing.T) {
	u, exe, out := newTestUpdater(t, fakeGitHub(t, false), "0.2.1", "y\n")
	if err := u.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, exe); got != "NEW BINARY" {
		t.Fatalf("binary = %q, want NEW BINARY", got)
	}
	if !strings.Contains(out.String(), "terminal UI") {
		t.Errorf("missing v0.3 notice in output:\n%s", out)
	}
	// Windows has no execute bits to check.
	if info, _ := os.Stat(exe); runtime.GOOS != "windows" && info.Mode().Perm() != 0o755 {
		t.Errorf("mode = %v, want 0755", info.Mode().Perm())
	}
}

func TestRunRefusesBadChecksum(t *testing.T) {
	u, exe, _ := newTestUpdater(t, fakeGitHub(t, true), "0.2.1", "y\n")
	if err := u.Run(context.Background()); err == nil || !strings.Contains(err.Error(), "checksum") {
		t.Fatalf("err = %v, want checksum mismatch", err)
	}
	if got := readFile(t, exe); got != "OLD BINARY" {
		t.Fatalf("binary was changed to %q", got)
	}
}

func TestRunCancelledLeavesBinary(t *testing.T) {
	u, exe, _ := newTestUpdater(t, fakeGitHub(t, false), "0.2.1", "\n")
	if err := u.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, exe); got != "OLD BINARY" {
		t.Fatalf("binary was changed to %q", got)
	}
}

func TestRunUpToDate(t *testing.T) {
	u, exe, out := newTestUpdater(t, fakeGitHub(t, false), "0.3.0", "")
	if err := u.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "up to date") || readFile(t, exe) != "OLD BINARY" {
		t.Fatalf("expected no change, output:\n%s", out)
	}
}

func TestRunRefusesDevBuild(t *testing.T) {
	u, _, _ := newTestUpdater(t, fakeGitHub(t, false), "dev", "y\n")
	if err := u.Run(context.Background()); err == nil {
		t.Fatal("dev build should not update")
	}
}

func TestNewer(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"0.3.0", "0.2.1", true},
		{"0.2.10", "0.2.9", true},
		{"1.0.0", "0.9.9", true},
		{"0.2.1", "0.2.1", false},
		{"0.2.0", "0.2.1", false},
		{"bad", "0.2.1", false},
	}
	for _, c := range cases {
		if got := newer(c.a, c.b); got != c.want {
			t.Errorf("newer(%q, %q) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}

func TestWindowsZipAndSwap(t *testing.T) {
	var zb bytes.Buffer
	zw := zip.NewWriter(&zb)
	w, _ := zw.Create("procstream.exe")
	w.Write([]byte("new exe"))
	zw.Close()
	bin, err := extractBinary(zb.Bytes(), "procstream.exe")
	if err != nil || string(bin) != "new exe" {
		t.Fatalf("zip: %q %v", bin, err)
	}
	dir := t.TempDir()
	exe := filepath.Join(dir, "procstream.exe")
	os.WriteFile(exe, []byte("old exe"), 0o755)
	if err := replace(exe, bin, "windows"); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(exe)
	old, _ := os.ReadFile(exe + ".old")
	if string(got) != "new exe" || string(old) != "old exe" {
		t.Fatalf("the running exe moves aside and the new one takes its name: %q / %q", got, old)
	}
}
