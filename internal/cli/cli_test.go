package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/andiahmadysp/glossa/internal/testbook"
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
