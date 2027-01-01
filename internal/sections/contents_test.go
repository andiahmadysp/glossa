package sections

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/andiahmadysp/glossa/internal/importer"
)

func prose(words int) importer.Block { return p(strings.Repeat("word ", words-1) + "end.") }

// listing makes a book of three parts with three untitled chapters each, and its contents.
func listing(words int) (blocks []importer.Block, contents []importer.Chapter) {
	for part := 1; part <= 3; part++ {
		contents = append(contents, importer.Chapter{Label: fmt.Sprintf("Part %d", part), Depth: 1, Block: len(blocks)})
		blocks = append(blocks, p(fmt.Sprintf("Part %d", part)))
		for ch := 1; ch <= 3; ch++ {
			label := fmt.Sprintf("Chapter %d.%d", part, ch)
			contents = append(contents, importer.Chapter{Label: label, Depth: 2, Block: len(blocks)})
			blocks = append(blocks, h(2, label), prose(words))
		}
	}
	return blocks, contents
}

func TestContentsLevelNearestTheWantedSize(t *testing.T) {
	blocks, contents := listing(2000)
	secs, report, err := Detect(blocks, Options{Contents: contents})
	if err != nil {
		t.Fatal(err)
	}
	if report.Method != "table of contents" || len(secs) != 9 || secs[0].Label != "Chapter 1.1" {
		t.Fatalf("%s: %d sections, first %q", report.Method, len(secs), secs[0].Label)
	}
	// the line naming the chapter is its label, not its text
	if secs[0].Words != 2000 {
		t.Errorf("words = %d", secs[0].Words)
	}
}

func TestShortContentsEntriesAreReadTogether(t *testing.T) {
	var blocks []importer.Block
	var contents []importer.Chapter
	for i := 1; i <= 40; i++ {
		contents = append(contents, importer.Chapter{Label: fmt.Sprintf("Tip %d", i), Depth: 1, Block: len(blocks)})
		blocks = append(blocks, h(1, fmt.Sprintf("Tip %d", i)), prose(150))
	}
	secs, _, err := Detect(blocks, Options{Contents: contents, Target: 1500})
	if err != nil {
		t.Fatal(err)
	}
	if len(secs) != 4 || secs[0].Label != "Tip 1 (+9 more)" {
		t.Fatalf("%d sections, first %q", len(secs), secs[0].Label)
	}
}

func TestContentsThatDoNotDescribeTheBookAreIgnored(t *testing.T) {
	blocks, _ := listing(2000)
	only := []importer.Chapter{{Label: "Start", Depth: 1, Block: 0}}
	_, report, err := Detect(blocks, Options{Contents: only})
	if err != nil {
		t.Fatal(err)
	}
	if report.Method != "headings (html h2)" {
		t.Errorf("method = %s", report.Method)
	}
}

func TestFrontAndBackEntriesAreLeftOut(t *testing.T) {
	blocks, contents := listing(2000)
	blocks = append([]importer.Block{p("All the chapters of the book.")}, blocks...)
	for i := range contents {
		contents[i].Block++
	}
	contents = append([]importer.Chapter{{Label: "Daftar Isi", Depth: 2, Block: 0}}, contents...)
	contents = append(contents, importer.Chapter{Label: "Tentang Penulis", Depth: 2, Block: len(blocks)})
	blocks = append(blocks, prose(300))
	secs, _, err := Detect(blocks, Options{Contents: contents})
	if err != nil {
		t.Fatal(err)
	}
	var labels []string
	for _, s := range secs {
		labels = append(labels, s.Label)
	}
	if len(labels) != 9 || slices.Contains(labels, "Daftar Isi") || slices.Contains(labels, "Tentang Penulis") {
		t.Errorf("labels = %q", labels)
	}
}

func TestOneChapterPerFile(t *testing.T) {
	var blocks []importer.Block
	file := func(name string, body ...importer.Block) {
		for _, b := range body {
			b.Src = name
			blocks = append(blocks, b)
		}
	}
	file("a.xhtml", p("Coffee"), prose(2000))
	file("b.xhtml", prose(500)) // the same story, cut in two files
	file("c.xhtml", p("The Letter\nNever Sent"), prose(900))
	file("d.xhtml", p("Yellow Cake"), prose(1800))
	file("e.xhtml", p("Brushing Teeth"), prose(1500))
	secs, report, err := Detect(blocks, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if report.Method != "one chapter per file" || len(secs) != 4 {
		t.Fatalf("%s: %d sections", report.Method, len(secs))
	}
	if secs[0].Words != 2500 || secs[1].Label != "The Letter Never Sent" {
		t.Errorf("first has %d words, second is %q", secs[0].Words, secs[1].Label)
	}
}
