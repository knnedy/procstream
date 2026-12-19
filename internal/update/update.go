// Package update replaces the running procstream binary with the latest GitHub release.
package update

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const maxDownload = 100 << 20

// Updater holds everything the update needs, so tests can point it at a fake server.
type Updater struct {
	APIBase string // e.g. https://api.github.com/repos/knnedy/procstream
	Client  *http.Client
	Current string // version of the running binary, without a leading v
	Exe     string // path of the binary to replace
	GOOS    string
	GOARCH  string
	In      io.Reader
	Out     io.Writer
	Yes     bool // skip the confirmation prompt
}

type release struct {
	TagName string `json:"tag_name"`
	HTMLURL string `json:"html_url"`
	Assets  []struct {
		Name string `json:"name"`
		URL  string `json:"browser_download_url"`
	} `json:"assets"`
}

// New returns an Updater for this machine and the real GitHub repository.
func New(current string, in io.Reader, out io.Writer, yes bool) (*Updater, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	return &Updater{
		APIBase: "https://api.github.com/repos/knnedy/procstream",
		Client:  &http.Client{Timeout: 2 * time.Minute},
		Current: strings.TrimPrefix(current, "v"),
		Exe:     exe,
		GOOS:    runtime.GOOS,
		GOARCH:  runtime.GOARCH,
		In:      in,
		Out:     out,
		Yes:     yes,
	}, nil
}

// Run checks for a newer release and, once confirmed, installs it over u.Exe.
func (u *Updater) Run(ctx context.Context) error {
	if _, ok := parseVersion(u.Current); !ok {
		return fmt.Errorf("this is a development build (%s); install a release to use update", u.Current)
	}

	fmt.Fprintln(u.Out, "checking for updates...")
	rel, err := u.latest(ctx)
	if err != nil {
		return fmt.Errorf("could not check for updates: %w", err)
	}
	latest := strings.TrimPrefix(rel.TagName, "v")
	if !newer(latest, u.Current) {
		fmt.Fprintf(u.Out, "procstream v%s is up to date\n", u.Current)
		return nil
	}

	fmt.Fprintf(u.Out, "update available: v%s -> v%s\n", u.Current, latest)
	if crossesToTUI(u.Current, latest) {
		fmt.Fprintln(u.Out, "note: v0.3 replaces the web dashboard with a terminal UI. Run `procstream` in a terminal after updating.")
	}
	if rel.HTMLURL != "" {
		fmt.Fprintf(u.Out, "release notes: %s\n", rel.HTMLURL)
	}
	if !u.Yes && !u.confirm("install it? [y/N] ") {
		fmt.Fprintln(u.Out, "update cancelled")
		return nil
	}

	if err := checkWritable(filepath.Dir(u.Exe)); err != nil {
		return fmt.Errorf("no permission to replace %s; run: sudo procstream update", u.Exe)
	}

	ext, binName := "tar.gz", "procstream"
	if u.GOOS == "windows" {
		ext, binName = "zip", "procstream.exe"
	}
	archiveName := fmt.Sprintf("procstream_%s_%s_%s.%s", latest, u.GOOS, u.GOARCH, ext)
	archiveURL, sumsURL := assetURL(rel, archiveName), assetURL(rel, "checksums.txt")
	if archiveURL == "" || sumsURL == "" {
		return fmt.Errorf("release v%s has no %s build", latest, u.GOOS+"/"+u.GOARCH)
	}

	sums, err := u.download(ctx, sumsURL)
	if err != nil {
		return fmt.Errorf("downloading checksums: %w", err)
	}
	want, err := checksumFor(sums, archiveName)
	if err != nil {
		return err
	}

	fmt.Fprintf(u.Out, "downloading %s...\n", archiveName)
	archive, err := u.download(ctx, archiveURL)
	if err != nil {
		return fmt.Errorf("downloading %s: %w", archiveName, err)
	}
	got := sha256.Sum256(archive)
	if hex.EncodeToString(got[:]) != want {
		return errors.New("checksum mismatch: the download is corrupt or was tampered with; nothing was changed")
	}

	bin, err := extractBinary(archive, binName)
	if err != nil {
		return err
	}
	if err := replace(u.Exe, bin, u.GOOS); err != nil {
		return fmt.Errorf("installing: %w", err)
	}
	fmt.Fprintf(u.Out, "updated to v%s\n", latest)
	return nil
}

func (u *Updater) latest(ctx context.Context) (*release, error) {
	body, err := u.download(ctx, u.APIBase+"/releases/latest")
	if err != nil {
		return nil, err
	}
	var rel release
	if err := json.Unmarshal(body, &rel); err != nil {
		return nil, err
	}
	if rel.TagName == "" {
		return nil, errors.New("no release found")
	}
	return &rel, nil
}

func (u *Updater) download(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "procstream-updater")
	resp, err := u.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", url, resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxDownload+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxDownload {
		return nil, errors.New("download is unexpectedly large")
	}
	return data, nil
}

func (u *Updater) confirm(prompt string) bool {
	fmt.Fprint(u.Out, prompt)
	line, _ := bufio.NewReader(u.In).ReadString('\n')
	answer := strings.ToLower(strings.TrimSpace(line))
	return answer == "y" || answer == "yes"
}

func assetURL(rel *release, name string) string {
	for _, a := range rel.Assets {
		if a.Name == name {
			return a.URL
		}
	}
	return ""
}

// checksumFor finds name's sha256 in a GoReleaser checksums.txt.
func checksumFor(sums []byte, name string) (string, error) {
	for _, line := range strings.Split(string(sums), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && fields[1] == name {
			return strings.ToLower(fields[0]), nil
		}
	}
	return "", fmt.Errorf("checksums.txt has no entry for %s", name)
}

func extractBinary(archive []byte, name string) ([]byte, error) {
	if bytes.HasPrefix(archive, []byte("PK\x03\x04")) { // Windows builds ship as zip
		zr, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
		if err != nil {
			return nil, err
		}
		for _, f := range zr.File {
			if f.Mode().IsRegular() && filepath.Base(f.Name) == name {
				rc, err := f.Open()
				if err != nil {
					return nil, err
				}
				defer rc.Close()
				return io.ReadAll(io.LimitReader(rc, maxDownload))
			}
		}
		return nil, fmt.Errorf("archive has no %s binary", name)
	}
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return nil, err
	}
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return nil, fmt.Errorf("archive has no %s binary", name)
		}
		if err != nil {
			return nil, err
		}
		if hdr.Typeflag == tar.TypeReg && filepath.Base(hdr.Name) == name {
			return io.ReadAll(io.LimitReader(tr, maxDownload))
		}
	}
}

func checkWritable(dir string) error {
	f, err := os.CreateTemp(dir, ".procstream-update-*")
	if err != nil {
		return err
	}
	name := f.Name()
	f.Close()
	return os.Remove(name)
}

// replace writes bin beside exe, then renames it over exe so the swap is atomic. Windows
// cannot replace a running .exe, so there the old one is moved aside first (see RemoveOld).
func replace(exe string, bin []byte, goos string) error {
	tmp, err := os.CreateTemp(filepath.Dir(exe), ".procstream-new-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(bin); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o755); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if goos == "windows" {
		old := exe + ".old"
		os.Remove(old) // a leftover from an earlier update
		if err := os.Rename(exe, old); err != nil {
			return err
		}
		if err := os.Rename(tmp.Name(), exe); err != nil {
			os.Rename(old, exe) // put the working one back
			return err
		}
		return nil
	}
	return os.Rename(tmp.Name(), exe)
}

// RemoveOld deletes the copy a Windows update moved aside; it was running then, not now.
func RemoveOld() {
	if exe, err := os.Executable(); err == nil {
		os.Remove(exe + ".old")
	}
}

// parseVersion reads "1.2.3"; pre-release suffixes like "-rc1" are ignored.
func parseVersion(v string) ([3]int, bool) {
	var out [3]int
	v, _, _ = strings.Cut(v, "-")
	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return out, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return out, false
		}
		out[i] = n
	}
	return out, true
}

func newer(a, b string) bool {
	va, okA := parseVersion(a)
	vb, okB := parseVersion(b)
	if !okA || !okB {
		return false
	}
	for i := range va {
		if va[i] != vb[i] {
			return va[i] > vb[i]
		}
	}
	return false
}

func crossesToTUI(current, latest string) bool {
	return !newer(current, "0.2.99") && newer(latest, "0.2.99")
}
