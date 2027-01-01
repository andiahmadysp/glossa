package glossary

import (
	"fmt"
	"strings"
	"testing"

	"github.com/andiahmadysp/glossa/internal/book"
	"github.com/andiahmadysp/glossa/internal/testbook"
)

func TestMatcher(t *testing.T) {
	m := NewMatcher(map[string]string{"drawing": "drawing", "drawing room": "room", "tom": "tom", "élan": "élan"})
	text := "Drawing room, Tom's drawing-room, atom, ÉLAN and drawings."
	var got []string
	r := []rune(text)
	for _, f := range m.Find(r) {
		got = append(got, string(r[f.Start:f.End])+"="+f.Key)
	}
	if fmt.Sprint(got) != "[Drawing room=room Tom=tom ÉLAN=élan]" {
		t.Fatalf("%v", got)
	}
	if n := NewExactMatcher(map[string]string{"Will": "Will"}).Find([]rune("I will see Will")); len(n) != 1 || n[0].Start != 11 {
		t.Fatalf("%v", n)
	}
}

func TestParse(t *testing.T) {
	r, err := Parse("Sure:\n```json\n{\"recap\":\"x\",\"words\":[{\"key\":\"a\"}, 5, {\"key\":\"b\",\"forms\":\"bad\"}]}\n```", true)
	if err != nil || r.Recap != "x" || len(r.Words) != 1 {
		t.Fatalf("%+v %v", r, err)
	}
	for _, bad := range []string{"no json", "{\"recap\":\"\"}", "{\"recap\": \"x\""} {
		if _, err := Parse(bad, true); err == nil {
			t.Errorf("Parse(%q) accepted", bad)
		}
	}
	if _, err := Parse(`{"words":[]}`, false); err != nil {
		t.Fatal(err)
	}
	if _, err := Parse(`{}`, false); err == nil {
		t.Fatal("a words reply needs words")
	}
}

func TestMerge(t *testing.T) {
	sec := book.Section{ID: "s001", Blocks: []book.Block{{"p", "He said \u201cthe lintel\nwas old\u201d and left the drawing-room."}}}
	g := book.Glossary{Words: []book.Word{{Key: "lintel"}}}
	word := func(key string, forms ...string) book.Word {
		return book.Word{Key: key, Forms: forms, Pos: "n.", En: "a thing", Tr: "benda", Level: 9}
	}
	added := Merge(&g, sec, Reply{
		Words: []book.Word{word("Lintel", "lintel"), word("drawing-room", "drawing-room"), word("invented", "invented"), word("give up", "gave up")},
		Sentences: []book.Sentence{{Quote: `said "the lintel was old"`, Plain: "p", Tr: "t"},
			{Quote: "not in the text", Plain: "p"}, {Quote: "He said", Plain: ""}},
	}, true)
	if added.Words != 1 || added.Sentences != 1 {
		t.Fatalf("%+v", added)
	}
	if w := g.Words[1]; w.Key != "drawing-room" || w.Level != 0 {
		t.Fatalf("%+v", w)
	}
	if q := g.Sentences[0].Quote; q != "said \u201cthe lintel\nwas old\u201d" {
		t.Fatalf("quote taken from the book: %q", q)
	}
}

func TestCheck(t *testing.T) {
	has := func(issues []Issue, part string) bool {
		for _, i := range issues {
			if strings.Contains(i.Message, part) {
				return true
			}
		}
		return false
	}
	english := Check("the man and the woman of the town was with that dog which had bones. "+testbook.Words(100), 3000, "id")
	if !has(english, "untranslated") || !Failed(english) {
		t.Fatal(english)
	}
	if !has(Check("Ini melambangkan harapan, yang mana "+testbook.Words(100), 3000, "id"), "interpretive") {
		t.Fatal("interpretive wording not flagged")
	}
	if !has(Check("pendek.", 3000, "id"), "too short") || !has(Check(testbook.Words(400), 3000, "id"), "too long") {
		t.Fatal("length not checked")
	}
	if got := Check(strings.Repeat("kata ", 130)+"selesai.", 3000, "id"); len(got) != 0 {
		t.Fatal(got)
	}
}

func TestNamesFinishingOutOfOrder(t *testing.T) {
	b := book.Open(t.TempDir())
	if err := b.Init(); err != nil {
		t.Fatal(err)
	}
	sections := []book.Section{
		{ID: "s001", Label: "One", Blocks: []book.Block{{"p", "Margaret waved. Thomas slept."}}},
		{ID: "s002", Label: "Two", Blocks: []book.Block{{"p", "Margaret wrote back."}}},
	}
	if err := b.SaveSections(sections, book.Report{}); err != nil {
		t.Fatal(err)
	}
	add := func(id, name, note string) {
		t.Helper()
		if _, err := addNames(b, sections, id, []book.Name{{Name: name, Note: note}}); err != nil {
			t.Fatal(err)
		}
	}
	first := func(name string) book.Name {
		t.Helper()
		names, err := b.Names()
		if err != nil {
			t.Fatal(err)
		}
		for _, n := range names {
			if n.Name == name {
				return n
			}
		}
		return book.Name{}
	}

	add("s002", "Margaret", "Sister, who turns out to be the heir.")
	add("s001", "Margaret", "Sister of the writer.")
	if got := first("Margaret"); got.Section != "s001" || got.Note != "Sister of the writer." {
		t.Fatalf("the note written earlier in the book wins: %+v", got)
	}
	add("s002", "Margaret", "Something later.")
	if got := first("Margaret"); got.Note != "Sister of the writer." {
		t.Fatalf("a later section changes nothing: %+v", got)
	}

	// notes.md is what the reader edits: an added line counts, a deleted one is gone
	if err := b.SaveNotes("## Names\n- Thomas: Their uncle.\n- Nobody: Not in the book.\n"); err != nil {
		t.Fatal(err)
	}
	if got := first("Thomas"); got.Section != "s001" {
		t.Fatalf("%+v", got)
	}
	if first("Margaret").Name != "" || first("Nobody").Name != "" {
		t.Fatal("deleted and unmentioned names must not appear")
	}
}

// A reply ends up on the screen, so it must not be able to drive the terminal.
func TestParseDropsControlCharacters(t *testing.T) {
	r, err := Parse(`{"recap":"a\u001b]52;c;x\u0007b","words":[{"key":"k\u009b","forms":["f\u001b"],"en":"e\r"}],"names":[{"name":"n\u001b[2J","note":"x\ny"}]}`, true)
	if err != nil {
		t.Fatal(err)
	}
	got := fmt.Sprintf("%q %q %q %q %q %q", r.Recap, r.Words[0].Key, r.Words[0].Forms[0], r.Words[0].En, r.Names[0].Name, r.Names[0].Note)
	if want := `"a]52;c;xb" "k" "f" "e" "n[2J" "x\ny"`; got != want {
		t.Fatalf("%s", got)
	}
}

func TestMatcherAfterAQuote(t *testing.T) {
	m := NewMatcher(map[string]string{"lintel": "lintel", "clock": "clock"})
	var got []string
	r := []rune("'Lintel,' he said. The o'clock bell. ‘Clock’ too.")
	for _, f := range m.Find(r) {
		got = append(got, string(r[f.Start:f.End]))
	}
	if fmt.Sprint(got) != "[Lintel Clock]" {
		t.Fatalf("%v", got)
	}
}

func TestNewNameInsideANote(t *testing.T) {
	b := book.Open(t.TempDir())
	if err := b.Init(); err != nil {
		t.Fatal(err)
	}
	secs := []book.Section{{ID: "s001"}, {ID: "s002"}}
	if _, err := addNames(b, secs, "s001", []book.Name{{Name: "Mira", Note: "sister of Tom, a friend of Annabel"}}); err != nil {
		t.Fatal(err)
	}
	// both appear inside Mira's note and are still new
	n, err := addNames(b, secs, "s002", []book.Name{{Name: "Tom", Note: "the miller"}, {Name: "Ann", Note: "a maid"}, {Name: "mira", Note: "again"}})
	if err != nil || n != 2 {
		t.Fatalf("added %d %v\n%s", n, err, b.Notes())
	}
	// a title on its own is not a name
	n, err = addNames(b, secs, "s002", []book.Name{{Name: "master", Note: "the boss"}, {Name: "The lieutenant", Note: "an officer"}})
	if err != nil || n != 0 {
		t.Fatalf("added %d %v\n%s", n, err, b.Notes())
	}
}
