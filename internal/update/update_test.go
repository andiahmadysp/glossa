package update

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// archive packs the program the way a release does for this system.
func archive(t *testing.T, program string) []byte {
	t.Helper()
	var buf bytes.Buffer
	if runtime.GOOS == "windows" {
		z := zip.NewWriter(&buf)
		w, err := z.Create("glossa.exe")
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(program))
		if err := z.Close(); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}
	gz := gzip.NewWriter(&buf)
	w := tar.NewWriter(gz)
	for name, body := range map[string]string{"LICENSE": "free", "glossa": program} {
		if err := w.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(body))
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// releases stands in for the release pages of the project. A bad sum is published when wrong is set.
func releases(t *testing.T, tag, program string, wrong bool) (Source, *int) {
	t.Helper()
	data := archive(t, program)
	sum := sha256.Sum256(data)
	if wrong {
		sum[0]++
	}
	asked := new(int)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/releases/latest":
			*asked++
			http.Redirect(w, r, "/releases/tag/"+tag, http.StatusFound)
		case "/releases/download/" + tag + "/checksums.txt":
			fmt.Fprintf(w, "0000  other.tar.gz\n%x  %s\n", sum, Asset())
		case "/releases/download/" + tag + "/" + Asset():
			_, _ = w.Write(data)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(s.Close)
	exe := filepath.Join(t.TempDir(), "glossa")
	if err := os.WriteFile(exe, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	return Source{Base: s.URL, Exe: exe}, asked
}

func TestVersions(t *testing.T) {
	for v, want := range map[string]bool{"0.1.1": true, "v0.1.1": true, "dev": false, "test": false, "v0.1.1+dirty": false,
		"v0.1.2-0.20270101000000-abcdef123456": false, "": false} {
		if Released(v) != want {
			t.Errorf("Released(%q) = %v", v, !want)
		}
	}
	for _, c := range []struct {
		latest, current string
		want            bool
	}{
		{"v0.1.2", "0.1.1", true}, {"v0.10.0", "v0.9.9", true}, {"v1.0.0", "0.9.0", true},
		{"v0.1.1", "0.1.1", false}, {"v0.1.0", "0.1.1", false}, {"v9.0.0", "dev", false}, {"", "0.1.1", false},
	} {
		if Newer(c.latest, c.current) != c.want {
			t.Errorf("Newer(%q, %q) = %v", c.latest, c.current, !c.want)
		}
	}
}

func TestInstall(t *testing.T) {
	s, _ := releases(t, "v0.2.0", "new program", false)
	if tag, err := s.Latest(context.Background()); err != nil || tag != "v0.2.0" {
		t.Fatal(tag, err)
	}
	if err := s.Install(context.Background(), "v0.2.0"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(s.Exe)
	if err != nil || string(data) != "new program" {
		t.Fatalf("%q %v", data, err)
	}
	if info, _ := os.Stat(s.Exe); runtime.GOOS != "windows" && info.Mode().Perm()&0o111 == 0 {
		t.Error("not executable:", info.Mode())
	}
	left, _ := filepath.Glob(filepath.Join(filepath.Dir(s.Exe), ".glossa-*"))
	if len(left) != 0 {
		t.Error("left behind:", left)
	}
}

// A download that does not match its published sum must not become the program.
func TestInstallRefusesABadDownload(t *testing.T) {
	s, _ := releases(t, "v0.2.0", "tampered", true)
	err := s.Install(context.Background(), "v0.2.0")
	if err == nil || !strings.Contains(err.Error(), "checksum") {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(s.Exe); string(data) != "old" {
		t.Fatalf("replaced anyway: %q", data)
	}
}

func TestCheckOnceADay(t *testing.T) {
	s, asked := releases(t, "v0.2.0", "x", false)
	cache := filepath.Join(t.TempDir(), "update.json")
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	for _, after := range []time.Duration{0, time.Hour, 23 * time.Hour} {
		if got := s.Check(context.Background(), cache, now.Add(after)); got != "v0.2.0" {
			t.Fatal(got)
		}
	}
	if *asked != 1 {
		t.Fatalf("asked %d times within a day", *asked)
	}
	s.Check(context.Background(), cache, now.Add(25*time.Hour))
	if *asked != 2 {
		t.Fatalf("asked %d times after a day", *asked)
	}
	// without a network the last answer stands, and the next try waits a day too
	offline := Source{Base: "http://127.0.0.1:1"}
	if got := offline.Check(context.Background(), cache, now.Add(60*time.Hour)); got != "v0.2.0" {
		t.Fatal(got)
	}
	s.Check(context.Background(), cache, now.Add(61*time.Hour))
	if *asked != 2 {
		t.Error("a failed try must count too")
	}
}
