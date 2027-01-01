package prompt

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/andiahmadysp/glossa/internal/book"
)

func TestSchemaOrderAndOptions(t *testing.T) {
	full := Schema(Options{Lang: "id", Sentences: true, IPA: true})
	var v map[string]any
	if err := json.Unmarshal([]byte(full), &v); err != nil {
		t.Fatal(err)
	}
	at := func(s string) int { return strings.Index(full, `"`+s+`":`) }
	if !(at("recap") < at("words") && at("words") < at("sentences") && at("sentences") < at("names")) {
		t.Fatal("field order:", full)
	}
	words := Schema(Options{Lang: "en", GlossOnly: true})
	for _, unwanted := range []string{"recap", "sentences", "names", `"tr"`, "ipa"} {
		if strings.Contains(words, unwanted) {
			t.Errorf("%s in %s", unwanted, words)
		}
	}
}

func TestRecapTarget(t *testing.T) {
	for words, want := range map[int]int{100: 80, 3000: 135, 10000: 220, 2100: 94} {
		if got := RecapTarget(words); got != want {
			t.Errorf("RecapTarget(%d) = %d, want %d", words, got, want)
		}
	}
}

func input(t *testing.T) Input {
	t.Helper()
	b := book.Open(t.TempDir())
	if err := b.Init(); err != nil {
		t.Fatal(err)
	}
	sections := []book.Section{
		{ID: "s001", Label: "One", Words: 3, Blocks: []book.Block{{"p", "Amir flew kites."}}},
		{ID: "s002", Label: "Two", Words: 5, Blocks: []book.Block{{"p", "Hassan ran under the lintel."}}},
		{ID: "s003", Label: "Three", Words: 2, Blocks: []book.Block{{"p", "Baba left."}}},
	}
	return Input{Book: b, Meta: book.Meta{Title: "Kites"}, Sections: sections,
		State:    book.State{Sections: map[string]*book.SectionState{"s001": {Status: book.Done, Gist: "Amir flies."}}},
		Glossary: book.Glossary{Words: []book.Word{{Key: "lintel", Forms: []string{"lintel"}}, {Key: "gable", Forms: []string{"gable"}}}},
		Notes:    "# Book notes\n\n## Names\n- Amir: narrator\n- Hassan (servant's son): friend\n- Soraya: later wife\n\n## Terms\n- kite: layang-layang\n"}
}

func TestPacket(t *testing.T) {
	in := input(t)
	got := Build(in, 1, Options{Lang: "id", Sentences: true, Known: map[string]bool{"under": true, "absent": true}})
	for _, want := range []string{"Hassan (servant's son)", "kite: layang-layang", "[One] Amir flies.", "Amir flew kites.",
		"# Already glossed words (do not repeat)\nlintel", "# Words the reader already knows (do not gloss)\nunder", "in Indonesian, about 80 words"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q", want)
		}
	}
	for _, unwanted := range []string{"Soraya", "Amir: narrator", "gable", "absent"} {
		if strings.Contains(got, unwanted) {
			t.Errorf("unexpected %q", unwanted)
		}
	}
	words := Build(in, 1, Options{Lang: "id", GlossOnly: true})
	if strings.Contains(words, "Book notes") || !strings.Contains(words, "## Glossary style") || strings.Contains(words, "## Recap style") {
		t.Error("the words packet has only the glossary rules")
	}
}

func TestStoryFromOldBooks(t *testing.T) {
	in := input(t)
	in.State = book.State{StorySoFar: "Everything so far.", Sections: map[string]*book.SectionState{"s001": {Status: book.Done}}}
	if story, _ := Story(in.Book, in.Sections, in.State, 1); story != "Everything so far." {
		t.Fatal(story)
	}
	in.State.Sections["s003"] = &book.SectionState{Status: book.Done}
	if story, _ := Story(in.Book, in.Sections, in.State, 1); story != "" {
		t.Fatal("an old summary that covers later sections would spoil:", story)
	}
}

func TestCustomStyle(t *testing.T) {
	b := book.Open(t.TempDir())
	library := t.TempDir()
	o := Options{Lang: "es", Library: library}
	if !strings.Contains(Style(b, o), "## Glossary style") {
		t.Fatal("no built in style")
	}
	for i, path := range []string{filepath.Join(library, "style.es.md"), filepath.Join(b.Root, "style.md")} {
		text := []string{"library style", "book style"}[i]
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := Style(b, o); got != text {
			t.Fatal(got)
		}
	}
}
