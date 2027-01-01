package text

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCleanTitle(t *testing.T) {
	for in, want := range map[string]string{
		"The Death of Ivan Ilyich (Centaur Classics)":        "The Death of Ivan Ilyich",
		"Dracula - Oxford World's Classics":                  "Dracula",
		"Pride and Prejudice [Penguin Classics] (z-lib.org)": "Pride and Prejudice",
		"Cosmos: A Personal Voyage":                          "Cosmos: A Personal Voyage",
		"(Penguin Classics)":                                 "(Penguin Classics)",
	} {
		if got := CleanTitle(in); got != want {
			t.Errorf("CleanTitle(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSlugify(t *testing.T) {
	for in, want := range map[string]string{"The Kite Runner!": "the-kite-runner", "  Éé  ": "book", "a__b": "a-b"} {
		if got := Slugify(in, "book"); got != want {
			t.Errorf("Slugify(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestGlossWorthy(t *testing.T) {
	for key, want := range map[string]bool{
		"lintel": true, "red herring": true, "out of": false, "give up": false, "the": false,
		"for her relations": false, "a gaggle": false, "dint,": false, "drawing-room": true,
	} {
		if got := GlossWorthy(key, []string{key}); got != want {
			t.Errorf("GlossWorthy(%q) = %v, want %v", key, got, want)
		}
	}
}

func TestContainsWord(t *testing.T) {
	for _, c := range []struct {
		text, form string
		want       bool
	}{
		{"a lintel.", "lintel", true}, {"lintels", "lintel", false}, {"élan", "lan", false},
		{"the drawing room", "drawing room", true}, {"", "x", false}, {"x", "", false},
	} {
		if got := ContainsWord(c.text, c.form); got != c.want {
			t.Errorf("ContainsWord(%q, %q) = %v", c.text, c.form, got)
		}
	}
}

func TestWriteJSONReplacesWholeFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "deep", "a.json")
	for _, v := range []map[string]string{{"a": "<first & longer value>"}, {"a": "b"}} {
		if err := WriteJSON(p, v); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(p)
	if err != nil || string(data) != "{\n \"a\": \"b\"\n}\n" {
		t.Fatalf("%q %v", data, err)
	}
	if left, _ := filepath.Glob(p + ".*"); len(left) != 0 {
		t.Fatalf("temporary files left: %v", left)
	}
}
