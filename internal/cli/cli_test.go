package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/andiahmadysp/glossa/internal/config"
	"github.com/andiahmadysp/glossa/internal/testbook"
	"github.com/andiahmadysp/glossa/internal/update"
)

type result struct {
	code        int
	out, errOut string
}

func setup(t *testing.T) func(stdin string, args ...string) result {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("GLOSSA_CONFIG", filepath.Join(dir, "config.json"))
	t.Setenv("GLOSSA_HOME", filepath.Join(dir, "library"))
	t.Setenv("GLOSSA_ENGINE", "")
	t.Setenv("GLOSSA_DEMO_FAST", "1")
	return func(stdin string, args ...string) result {
		var out, errOut bytes.Buffer
		e := &env{ctx: context.Background(), in: strings.NewReader(stdin), out: &out, errOut: &errOut}
		code := e.run(args, "test")
		return result{code, out.String(), errOut.String()}
	}
}

func want(t *testing.T, r result, code int, parts ...string) {
	t.Helper()
	if r.code != code {
		t.Fatalf("exit %d, want %d\nstdout: %s\nstderr: %s", r.code, code, r.out, r.errOut)
	}
	for _, p := range parts {
		if !strings.Contains(r.out+r.errOut, p) {
			t.Fatalf("missing %q in\nstdout: %s\nstderr: %s", p, r.out, r.errOut)
		}
	}
}

func TestFlagsAnywhere(t *testing.T) {
	f := flag.NewFlagSet("x", flag.ContinueOnError)
	n := f.Int("limit", 0, "")
	v := f.Bool("v", false, "")
	rest, err := parse(f, []string{"a", "--limit", "3", "b", "-v", "--", "-c"})
	if err != nil || *n != 3 || !*v || fmt.Sprint(rest) != "[a b -c]" {
		t.Fatal(rest, *n, *v, err)
	}
}

func TestWholeBook(t *testing.T) {
	glossa := setup(t)
	path := testbook.EPUB(t, "Walden", "Thoreau", nil, testbook.Chapter(1, 600), testbook.Chapter(2, 600), testbook.Chapter(3, 600))

	want(t, glossa("", "help"), OK, "glossa add walden.epub")
	want(t, glossa(""), OK, "Examples:") // not a terminal: help, never a screen
	want(t, glossa("", "help", "run"), OK, "--stop-at")
	want(t, glossa("", "run", "--help"), OK, "--retry-flagged")
	want(t, glossa("", "version"), OK, "glossa test")
	want(t, glossa("", "list"), OK, "No books yet")
	want(t, glossa("", "add", path, "--preview"), OK, "Preview only", "3 sections")
	want(t, glossa("", "list", "--json"), OK, "[]")
	want(t, glossa("", path), OK, "Added.") // a file path alone adds it
	want(t, glossa("", "add", path), Failure, "--force")
	want(t, glossa("", "run", "--engine", "demo", "--limit", "2"), OK, "completed: 2 done")

	var status struct {
		Done, Pending int
		Next          string
	}
	r := glossa("", "status", "walden", "--json")
	want(t, r, OK)
	if err := json.Unmarshal([]byte(r.out), &status); err != nil || status.Done != 2 || status.Next != "s003" {
		t.Fatal(r.out, err)
	}

	want(t, glossa("", "next"), OK, "# This section: Chapter 3", "shaped like")
	reply := `{"recap":"` + strings.Repeat("kata ", 90) + `selesai.","gist":"g","words":[{"key":"paragraph","forms":["paragraph"],"pos":"n.","en":"a block of text","tr":"paragraf","level":1}],"sentences":[],"names":[]}`
	want(t, glossa("not json", "submit"), Failure, "no JSON object")
	want(t, glossa(reply, "submit"), OK, "s003  done", "1 word,")
	want(t, glossa("", "next"), OK, "all sections done")

	want(t, glossa("", "build"), OK, "Built ", "3 sections, 3 recaps, 1 word marked")
	want(t, glossa("", "build", "--clean"), OK, "Built ")
	want(t, glossa("", "attach", "walden", path), OK, "Kept the original", "That file has no cover")
	want(t, glossa("", "cover", path), Failure, "has no cover")
	want(t, glossa("", "cover", testbook.File(t, "c.jpg", "\xff\xd8\xff\xe0")), OK, "Cover set")
	want(t, glossa("", "cover"), Usage, "give a file")
	want(t, glossa("", "export"), OK, "1 card written")
	want(t, glossa("", "known", "add", "Paragraph"), OK, "1 word changed")
	want(t, glossa("", "known"), OK, "paragraph")
	want(t, glossa("", "check"), OK)
	want(t, glossa("", "redo", "s001"), OK, "Pending again: 1 section.")
	want(t, glossa("", "redo", "--all"), Failure, "--yes")
	want(t, glossa("", "redo", "--all", "--yes"), OK, "3 sections")
	want(t, glossa("", "remove", "walden"), Failure, "--yes")
	want(t, glossa("", "remove", "walden", "--yes"), OK, "Removed")
}

func TestConfig(t *testing.T) {
	glossa := setup(t)
	want(t, glossa("", "config"), OK, "Reading", "stop_at")
	want(t, glossa("", "config", "set", "language", "es"), OK)
	want(t, glossa("", "config", "get", "language"), OK, "es")
	want(t, glossa("", "config", "set", "command", "tool", "--fast"), Usage) // flags belong to glossa
	want(t, glossa("", "config", "set", "command", "--", "tool --fast"), OK)
	want(t, glossa("", "config", "set", "parallel", "0"), Usage, "from 1 to 8")
	want(t, glossa("", "config", "set", "nope", "1"), Usage, "unknown setting")
	want(t, glossa("", "config", "--json"), OK, `"language": "es"`)
	want(t, glossa("", "config", "path"), OK, "config.json")
}

func TestMistakes(t *testing.T) {
	glossa := setup(t)
	want(t, glossa("", "frobnicate"), Usage, "unknown command")
	want(t, glossa("", "add"), Usage, "give one EPUB or TXT file")
	want(t, glossa("", "add", "/no/such.epub"), Failure, "no file at")
	want(t, glossa("", "build", "--nope"), Usage)
	want(t, glossa("", "run"), Failure, "no books yet")
	want(t, glossa("", "review"), Failure)
	want(t, glossa("", "open"), Failure, "need a terminal")
}

func TestOldFlagsStillWork(t *testing.T) {
	glossa := setup(t)
	want(t, glossa("", "add", testbook.EPUB(t, "Walden", "Thoreau", nil, testbook.Chapter(1, 600), testbook.Chapter(2, 600), testbook.Chapter(3, 600))), OK)
	want(t, glossa("", "next", "-b", "walden"), OK, "# This section: Chapter 1")
	want(t, glossa("", "redo", "s001", "-b", "walden"), OK)
	want(t, glossa("", "run", "walden", "--engine", "demo", "--timeout", "600", "--limit", "1"), OK)
	want(t, glossa("", "run", "--timeout", "soon"), Usage)
	want(t, glossa("", "help", "next"), OK, "-b, --book BOOK")
}

// releasePage stands in for the project's releases, with tag as the newest.
func releasePage(t *testing.T, tag string) {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/releases/latest" {
			http.Redirect(w, r, "/releases/tag/"+tag, http.StatusFound)
			return
		}
		http.NotFound(w, r)
	}))
	was := update.GitHub
	update.GitHub = update.Source{Base: s.URL, Exe: filepath.Join(t.TempDir(), "glossa")} // never the test binary
	t.Cleanup(func() { s.Close(); update.GitHub = was })
}

func TestUpdate(t *testing.T) {
	setup(t)
	releasePage(t, "v0.2.0")
	run := func(version string, terminal bool, args ...string) result {
		var out, errOut bytes.Buffer
		e := &env{ctx: context.Background(), in: strings.NewReader(""), out: &out, errOut: &errOut, tty: terminal, errTTY: terminal}
		code := e.run(args, version)
		return result{code, out.String(), errOut.String()}
	}
	for _, name := range []string{"CI", "NO_UPDATE_NOTIFIER", "GLOSSA_NO_UPDATE_NOTIFIER"} {
		t.Setenv(name, "")
	}
	want(t, run("0.1.0", false, "update", "--check"), OK, "0.2.0 is out", "you have 0.1.0", "glossa update")
	want(t, run("0.2.0", false, "update"), OK, "newest")
	want(t, run("dev", false, "update"), Failure, "built from source")
	want(t, run("0.1.0", false, "update"), Failure, "checksums.txt") // announced but nothing to download

	// the notice: only for a person at a terminal, on stderr, and it can be turned off
	r := run("0.1.0", true, "list")
	if !strings.Contains(r.errOut, "0.2.0 is out") || strings.Contains(r.out, "0.2.0") {
		t.Errorf("no notice: %+v", r)
	}
	quiet := func(why string, r result) {
		if strings.Contains(r.out+r.errOut, "is out") {
			t.Errorf("%s: %+v", why, r)
		}
	}
	quiet("a pipe", run("0.1.0", false, "list"))
	quiet("up to date", run("0.2.0", true, "list"))
	quiet("from source", run("dev", true, "list"))
	t.Setenv("CI", "true")
	quiet("in CI", run("0.1.0", true, "list"))
	t.Setenv("CI", "")
	quiet("the command that turns it off", run("0.1.0", true, "config", "set", "update_check", "off"))
	quiet("turned off", run("0.1.0", true, "list"))
}

func TestBrokenSettingsAreNotOverwritten(t *testing.T) {
	glossa := setup(t)
	broken := `{"language": "es",`
	if err := os.WriteFile(config.Path(), []byte(broken), 0o644); err != nil {
		t.Fatal(err)
	}
	want(t, glossa("", "config", "set", "names", "off"), Failure, "glossa config reset")
	if data, err := os.ReadFile(config.Path()); err != nil || string(data) != broken {
		t.Fatalf("%q %v", data, err)
	}
	want(t, glossa("", "config", "reset"), OK)
	want(t, glossa("", "config", "set", "names", "off"), OK)
}

func TestDoctorFollowsTheEnvironment(t *testing.T) {
	glossa := setup(t)
	t.Setenv("PATH", t.TempDir())
	t.Setenv("GLOSSA_ENGINE", "custom")
	t.Setenv("GLOSSA_ENGINE_CMD", "cat")
	want(t, glossa("", "doctor"), OK, "Your own command")
}

// fourChapters adds a book of four sections to a fresh library.
func fourChapters(t *testing.T) func(stdin string, args ...string) result {
	t.Helper()
	glossa := setup(t)
	want(t, glossa("", "add", testbook.EPUB(t, "Walden", "Thoreau", nil, testbook.Chapter(1, 600), testbook.Chapter(2, 600),
		testbook.Chapter(3, 600), testbook.Chapter(4, 600))), OK)
	return glossa
}

func TestBuildWarnsAboutMissingRecaps(t *testing.T) {
	glossa := fourChapters(t)
	want(t, glossa("", "run", "--engine", "demo", "--limit", "3"), OK)
	want(t, glossa("", "build"), OK, "Some sections have no recap yet.")
	want(t, glossa("", "run", "--engine", "demo"), OK)
	if r := glossa("", "build"); strings.Contains(r.out, "no recap yet") {
		t.Fatal(r.out)
	}
	// before the next section: the last recap is never shown, so it is not missed
	want(t, glossa("", "config", "set", "recaps", "before"), OK)
	want(t, glossa("", "redo", "s004"), OK)
	if r := glossa("", "build"); strings.Contains(r.out, "no recap yet") {
		t.Fatal(r.out)
	}
}

func TestNothingToDoSaysSo(t *testing.T) {
	glossa := fourChapters(t)
	want(t, glossa("", "check"), OK, "Nothing to check.")
	want(t, glossa("", "check", "s999"), Failure, `no section "s999"`)
	want(t, glossa("", "export"), Failure, "no words to export yet")
	want(t, glossa("", "help", "nope"), Usage, `unknown command "nope"`)
	want(t, glossa("", "help", "ls"), OK, "glossa list")
	want(t, glossa("", "help", "help"), OK, "Examples:")
}
