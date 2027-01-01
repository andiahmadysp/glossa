// Package update tells whether a newer glossa has been released and replaces the running
// program with it. It is the only part of glossa that uses the network on its own.
package update

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/andiahmadysp/glossa/internal/text"
)

// Source is where releases come from.
type Source struct {
	Base string // the project page, releases are under it
	Exe  string // the program to replace; empty means the running one
}

// GitHub is the project's own releases. Tests point it elsewhere.
var GitHub = Source{Base: "https://github.com/andiahmadysp/glossa"}

const (
	every    = 24 * time.Hour
	maxSum   = 1 << 20
	maxBytes = 100 << 20
)

var versionRe = regexp.MustCompile(`^v?(\d+)\.(\d+)\.(\d+)$`)

func parse(v string) []int {
	m := versionRe.FindStringSubmatch(v)
	if m == nil {
		return nil
	}
	var out []int
	for _, part := range m[1:] {
		n, _ := strconv.Atoi(part)
		out = append(out, n)
	}
	return out
}

// Released reports whether a version names a release. A build from source does not, and is left alone.
func Released(v string) bool { return parse(v) != nil }

// Newer reports whether latest is a later release than current.
func Newer(latest, current string) bool {
	l, c := parse(latest), parse(current)
	return l != nil && c != nil && slices.Compare(l, c) > 0
}

// Allowed reports whether to look for a new version without being asked.
func Allowed(setting bool) bool {
	return setting && os.Getenv("GLOSSA_NO_UPDATE_NOTIFIER") == "" && os.Getenv("NO_UPDATE_NOTIFIER") == "" && os.Getenv("CI") == ""
}

// secure keeps a download that began over HTTPS from being redirected off it.
func secure(req *http.Request, via []*http.Request) error {
	if via[0].URL.Scheme == "https" && req.URL.Scheme != "https" {
		return errors.New("refusing to leave HTTPS")
	}
	if len(via) >= 10 {
		return errors.New("too many redirects")
	}
	return nil
}

func get(ctx context.Context, client *http.Client, url string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "glossa")
	return client.Do(req)
}

// Latest returns the tag of the newest release, such as v0.2.0. It reads where the "latest
// release" page leads, which needs no API and has no rate limit to run into.
func (s Source) Latest(ctx context.Context) (string, error) {
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := get(ctx, client, s.Base+"/releases/latest")
	if err != nil {
		return "", err
	}
	res.Body.Close()
	tag := path.Base(res.Header.Get("Location"))
	if !Released(tag) {
		return "", fmt.Errorf("no release found at %s (%s)", s.Base, res.Status)
	}
	return tag, nil
}

type state struct {
	Checked time.Time `json:"checked"`
	Latest  string    `json:"latest"`
}

// Check returns the newest release tag, asking at most once a day and otherwise repeating what
// it learned last. It never fails: an update notice is not worth an error.
func (s Source) Check(ctx context.Context, cache string, now time.Time) string {
	var st state
	_ = text.ReadJSON(cache, &st)
	if age := now.Sub(st.Checked); age >= 0 && age < every {
		return st.Latest
	}
	if tag, err := s.Latest(ctx); err == nil {
		st.Latest = tag
	}
	st.Checked = now
	_ = text.WriteJSON(cache, st)
	return st.Latest
}

// Asset is the name of the release file for this system, as .goreleaser.yaml writes it.
func Asset() string {
	ext := "tar.gz"
	if runtime.GOOS == "windows" {
		ext = "zip"
	}
	return "glossa_" + runtime.GOOS + "_" + runtime.GOARCH + "." + ext
}

func (s Source) download(ctx context.Context, tag, name string, limit int) ([]byte, error) {
	res, err := get(ctx, &http.Client{CheckRedirect: secure}, s.Base+"/releases/download/"+tag+"/"+name)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s of %s: %s", name, tag, res.Status)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, int64(limit)+1))
	if err == nil && len(data) > limit {
		err = fmt.Errorf("%s is larger than expected", name)
	}
	return data, err
}

// Install downloads a release, checks it against the published checksum and puts it in place of
// the program. Nothing changes unless every step before the last one works.
func (s Source) Install(ctx context.Context, tag string) error {
	exe := s.Exe
	if exe == "" {
		var err error
		if exe, err = os.Executable(); err != nil {
			return err
		}
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	sums, err := s.download(ctx, tag, "checksums.txt", maxSum)
	if err != nil {
		return err
	}
	want := ""
	for _, line := range strings.Split(string(sums), "\n") {
		if f := strings.Fields(line); len(f) == 2 && f[1] == Asset() {
			want = f[0]
		}
	}
	if want == "" {
		return fmt.Errorf("release %s has no file for %s %s", tag, runtime.GOOS, runtime.GOARCH)
	}
	data, err := s.download(ctx, tag, Asset(), maxBytes)
	if err != nil {
		return err
	}
	if got := sha256.Sum256(data); hex.EncodeToString(got[:]) != want {
		return errors.New("the download does not match its checksum, nothing was changed")
	}
	program, err := unpack(data)
	if err != nil {
		return err
	}
	return replace(exe, program)
}

// unpack takes the one program file out of a release archive; no other name is read.
func unpack(data []byte) ([]byte, error) {
	read := func(r io.Reader) ([]byte, error) {
		out, err := io.ReadAll(io.LimitReader(r, maxBytes+1))
		if err == nil && len(out) > maxBytes {
			err = errors.New("the program in the download is larger than expected")
		}
		return out, err
	}
	if runtime.GOOS == "windows" {
		z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			return nil, err
		}
		for _, f := range z.File {
			if f.Name == "glossa.exe" {
				r, err := f.Open()
				if err != nil {
					return nil, err
				}
				defer r.Close()
				return read(r)
			}
		}
		return nil, errors.New("no glossa.exe in the download")
	}
	gz, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	t := tar.NewReader(gz)
	for {
		h, err := t.Next()
		if err != nil {
			return nil, fmt.Errorf("no glossa in the download: %w", err)
		}
		if h.Name == "glossa" && h.Typeflag == tar.TypeReg {
			return read(t)
		}
	}
}

// replace swaps the program file. The new one is written beside it first and renamed over it, so
// a failure leaves the old program working. Windows does not let a running program be overwritten,
// but does let it be renamed, so the old one is moved aside and removed at the next start.
func replace(exe string, program []byte) (err error) {
	tmp, err := os.CreateTemp(filepath.Dir(exe), ".glossa-*")
	if err != nil {
		if errors.Is(err, fs.ErrPermission) {
			return fmt.Errorf("no permission to write in %s. Install again the way you did before, with enough rights", filepath.Dir(exe))
		}
		return err
	}
	defer os.Remove(tmp.Name()) // gone already when the rename worked
	_, err = tmp.Write(program)
	if err == nil {
		err = tmp.Chmod(0o755)
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if runtime.GOOS != "windows" {
		return os.Rename(tmp.Name(), exe)
	}
	old := exe + ".old"
	_ = os.Remove(old)
	if err := os.Rename(exe, old); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), exe); err != nil {
		_ = os.Rename(old, exe)
		return err
	}
	return nil
}

// Tidy removes what an update on Windows had to leave behind.
func Tidy() {
	if runtime.GOOS == "windows" {
		if exe, err := os.Executable(); err == nil {
			_ = os.Remove(exe + ".old")
		}
	}
}
