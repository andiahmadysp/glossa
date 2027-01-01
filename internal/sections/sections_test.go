package sections

import (
	"fmt"
	"strings"
	"testing"

	"github.com/andiahmadysp/glossa/internal/importer"
	"github.com/andiahmadysp/glossa/internal/testbook"
)

func p(s string) importer.Block        { return importer.Block{T: "p", X: s} }
func h(n int, s string) importer.Block { return importer.Block{T: "h", Level: n, X: s} }

func labels(t *testing.T, blocks []importer.Block, o Options) ([]string, string) {
	t.Helper()
	secs, report, err := Detect(blocks, o)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, s := range secs {
		out = append(out, s.Label)
	}
	return out, report.Method
}

func TestHeadingPatterns(t *testing.T) {
	for line, kind := range map[string]string{
		"Chapter 4": "kw:chapter", "CHAPTER IV. The Storm": "kw:chapter", "ch. 2": "kw:ch", "Part Two": "kw:part",
		"Epilogue": "special", "XIV.": "roman", "12": "num", "3. A Walk": "numtitle", "THE LONG NIGHT": "caps",
		"He said nothing.": "", "I. It was a very long sentence that keeps going on and on past the limit of twelve words here.": "",
	} {
		got, ok := HeadingInfo(line)
		if got.Kind != kind || ok != (kind != "") {
			t.Errorf("HeadingInfo(%q) = %v %v, want %q", line, got, ok, kind)
		}
	}
}

func TestContentsListIgnored(t *testing.T) {
	var blocks []importer.Block
	for i := 1; i <= 4; i++ {
		blocks = append(blocks, p(fmt.Sprintf("Chapter %d", i)))
	}
	for i := 1; i <= 4; i++ {
		blocks = append(blocks, p(fmt.Sprintf("Chapter %d", i)), p(testbook.Words(400)))
	}
	got, method := labels(t, blocks, Options{})
	if fmt.Sprint(got) != "[Chapter 1 Chapter 2 Chapter 3 Chapter 4]" || method != "headings (kw:chapter)" {
		t.Fatalf("%v %s", got, method)
	}
}

func TestSizeFallback(t *testing.T) {
	var blocks []importer.Block
	for range 30 {
		blocks = append(blocks, p(testbook.Words(200)))
	}
	got, method := labels(t, blocks, Options{Target: 1500})
	if fmt.Sprint(got) != "[Part 1 Part 2 Part 3 Part 4]" || !strings.HasPrefix(method, "size-based") {
		t.Fatalf("%v %s", got, method)
	}
}

func TestManualBoundaries(t *testing.T) {
	blocks := []importer.Block{p("Intro words."), p("START ONE"), p(testbook.Words(300)), p("START TWO"), p(testbook.Words(300))}
	got, method := labels(t, blocks, Options{Boundaries: []importer.Boundary{{Anchor: "START ONE", Label: "First"}, {Anchor: "START TWO"}}})
	if fmt.Sprint(got) != "[First START TWO]" || method != "manual boundaries" {
		t.Fatalf("%v %s", got, method)
	}
	if _, _, err := Detect(blocks, Options{Boundaries: []importer.Boundary{{Anchor: "NOPE"}}}); err == nil {
		t.Fatal("expected an error for a missing anchor")
	}
}

func TestTablesOfContentsAndTitlePagesDropped(t *testing.T) {
	blocks := []importer.Block{h(2, "by Jane Roe"), h(2, "Contents"), p("Letter 1"), p("Letter 2"), p("Letter 3"), p("Letter 4")}
	for i := 1; i <= 4; i++ {
		blocks = append(blocks, h(2, fmt.Sprintf("Letter %d", i)), p(testbook.Words(500)))
	}
	got, _ := labels(t, blocks, Options{})
	if fmt.Sprint(got) != "[Letter 1 Letter 2 Letter 3 Letter 4]" {
		t.Fatalf("%v", got)
	}
}

func TestCaptionsAreNotChapters(t *testing.T) {
	var blocks []importer.Block
	for i, title := range []string{"Chapter 1", "A picture of a horse", "He rode away. CHAPTER 2.", "Chapter 3", "Chapter 4"} {
		blocks = append(blocks, h(2, title), p(fmt.Sprintf("Body %d. %s", i, testbook.Words(400))))
	}
	got, _ := labels(t, blocks, Options{})
	if fmt.Sprint(got) != "[Chapter 1 CHAPTER 2 Chapter 3 Chapter 4]" {
		t.Fatalf("%v", got)
	}
}

func TestItalicsAndLineBreaksKeepAnchor(t *testing.T) {
	a, _, err := Detect([]importer.Block{{T: "p", X: "one\ntwo " + testbook.Words(200), Em: []importer.Span{{0, 3}}}}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := Detect([]importer.Block{p("one two " + testbook.Words(200))}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if a[0].Anchor != b[0].Anchor || len(a[0].Em["0"]) != 1 {
		t.Fatalf("anchor %s %s, em %v", a[0].Anchor, b[0].Anchor, a[0].Em)
	}
}
