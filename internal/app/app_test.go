package app

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/andiahmadysp/glossa/internal/book"
	"github.com/andiahmadysp/glossa/internal/config"
	"github.com/andiahmadysp/glossa/internal/testbook"
)

func testApp(t *testing.T) App {
	t.Helper()
	t.Setenv("GLOSSA_HOME", "")
	t.Setenv("GLOSSA_ENGINE", "")
	c := config.Default()
	c.Library, c.Language = t.TempDir(), "id"
	return App{Config: c}
}

func TestImportAgainKeepsWork(t *testing.T) {
	a := testApp(t)
	path := testbook.EPUB(t, "Kites (Penguin Classics)", "K", []byte("img"), testbook.Chapter(1, 400), testbook.Chapter(2, 400), testbook.Chapter(3, 400))
	d, err := a.Prepare(AddOptions{Path: path})
	if err != nil {
		t.Fatal(err)
	}
	if d.Slug != "kites" || d.Lang != "id" || d.Existing || len(d.Sections) != 3 {
		t.Fatalf("%+v", d)
	}
	b, _, err := a.Save(d)
	if err != nil {
		t.Fatal(err)
	}
	if data, ext := b.Cover(); string(data) != "img" || ext != "jpg" {
		t.Fatal("cover not saved")
	}
	st, _ := b.State()
	st.Entry("s002").Status = book.Done
	st.Entry("s002").Gist = "Two happened."
	if err := b.SaveState(st); err != nil {
		t.Fatal(err)
	}
	if err := b.SaveRecap("s002", "Recap two."); err != nil {
		t.Fatal(err)
	}
	if err := b.SaveGlossary(book.Glossary{Sentences: []book.Sentence{{Section: "s002", Quote: "q"}, {Section: "s001", Quote: "gone"}}}); err != nil {
		t.Fatal(err)
	}

	// the same book with a new first chapter: ids move, the work follows the text
	prologue := testbook.Doc{Name: "p.xhtml", Body: "<h1>Chapter 0</h1><p>Before everything. " + testbook.Words(400) + "</p>"}
	changed := testbook.Chapter(1, 400)
	changed.Body = strings.Replace(changed.Body, "Paragraph 1 begins", "Rewritten opening", 1)
	d, err = a.Prepare(AddOptions{Path: testbook.EPUB(t, "Kites", "K", nil, prologue, changed, testbook.Chapter(2, 400), testbook.Chapter(3, 400))})
	if err != nil {
		t.Fatal(err)
	}
	if !d.Existing {
		t.Fatal("not recognised as the same book")
	}
	b, kept, err := a.Save(d)
	if err != nil {
		t.Fatal(err)
	}
	st, _ = b.State()
	if kept != 1 || b.Recap("s003") != "Recap two." || b.Recap("s002") != "" || st.Sections["s003"].Gist != "Two happened." || st.Status("s002") != book.Pending {
		t.Fatalf("kept %d, %+v", kept, st.Sections)
	}
	g, _ := b.Glossary()
	if len(g.Sentences) != 1 || g.Sentences[0].Section != "s003" {
		t.Fatalf("%+v", g.Sentences)
	}
}

func TestFindBook(t *testing.T) {
	a := testApp(t)
	if _, err := a.Find(""); err == nil || !strings.Contains(err.Error(), "no books yet") {
		t.Fatal(err)
	}
	for _, name := range []string{"walden", "walking"} {
		b := book.Open(filepath.Join(a.Config.Library, name))
		if err := b.Init(); err != nil {
			t.Fatal(err)
		}
		_ = b.SaveMeta(book.Meta{Title: name})
		_ = b.SaveSections(nil, book.Report{})
	}
	if b, err := a.Find("walde"); err != nil || b.Folder() != "walden" {
		t.Fatal(err)
	}
	for _, bad := range []string{"wal", "nothing", ""} {
		if _, err := a.Find(bad); err == nil {
			t.Errorf("Find(%q) should fail", bad)
		}
	}
	inside := filepath.Join(a.Config.Library, "walden", "recaps")
	if b, err := a.Library().Find("", inside); err != nil || b.Folder() != "walden" {
		t.Fatal(err)
	}
}

func TestCleanPath(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix paths")
	}
	home, _ := os.UserHomeDir()
	for in, want := range map[string]string{
		"'/a/My Book.epub' ":      "/a/My Book.epub",
		`"/a/b.epub"`:             "/a/b.epub",
		`/a/My\ Book\ \(1\).epub`: "/a/My Book (1).epub",
		"file:///a/My%20Book.txt": "/a/My Book.txt",
		"~/b.epub":                filepath.Join(home, "b.epub"),
	} {
		if got := CleanPath(in); got != want {
			t.Errorf("CleanPath(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestEnginePrecedence(t *testing.T) {
	a := testApp(t)
	if got := a.EngineName("", book.Meta{}); got != "claude" {
		t.Fatal(got)
	}
	t.Setenv("GLOSSA_ENGINE", "copilot")
	for _, c := range []struct{ flag, meta, want string }{{"", "", "copilot"}, {"", "codex", "codex"}, {"gemini", "codex", "gemini"}} {
		if got := a.EngineName(c.flag, book.Meta{Engine: c.meta}); got != c.want {
			t.Errorf("%+v got %s", c, got)
		}
	}
}

func TestAnki(t *testing.T) {
	a := testApp(t)
	d, err := a.Prepare(AddOptions{Path: testbook.File(t, "b.txt", "He looked up. The old lintel <sagged> badly. Then he left.\n")})
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := a.Save(d)
	if err != nil {
		t.Fatal(err)
	}
	_ = b.SaveGlossary(book.Glossary{Words: []book.Word{{Key: "lintel", Forms: []string{"lintel"}, Pos: "n.", En: "beam", Tr: "ambang"},
		{Key: "absent", Forms: []string{"absent"}, Pos: "n.", En: "x", Tr: "y"}}})
	path, n, err := a.Anki(b, "")
	if err != nil || n != 1 {
		t.Fatal(n, err)
	}
	data, _ := os.ReadFile(path)
	want := "<b>lintel</b><br><small>The old <b>lintel</b> &lt;sagged&gt; badly.</small>\t<i>n.</i> beam<br>ambang\n"
	if !strings.HasSuffix(string(data), want) || !strings.HasPrefix(string(data), "#separator:tab\n") {
		t.Fatalf("%q", data)
	}
}

func TestSettings(t *testing.T) {
	t.Setenv("GLOSSA_CONFIG", filepath.Join(t.TempDir(), "c.json"))
	c, exists, err := config.Load()
	if err != nil || exists {
		t.Fatal("first run expected", err)
	}
	c.Parallel, c.Words = 5, "rare"
	if err := config.Save(c); err != nil {
		t.Fatal(err)
	}
	if got, exists, _ := config.Load(); !exists || got.Parallel != 5 || got.MinLevel() != 3 {
		t.Fatalf("%+v", got)
	}
	if err := os.WriteFile(config.Path(), []byte(`{"parallel":99,"words":"nonsense","engine":"claude"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, _, _ := config.Load(); got.Parallel != 3 || got.Words != "all" || !got.Sentences {
		t.Fatalf("invalid values must fall back: %+v", got)
	}
	for _, s := range config.Settings {
		def := config.Default()
		if err := s.Set(&def, s.Get(def)); err != nil {
			t.Errorf("default of %s is not valid: %v", s.Key, err)
		}
		if s.Help == "" || s.Label == "" || s.Group == "" {
			t.Errorf("%s is not described", s.Key)
		}
	}
}

// A book file must not be able to drive the terminal, and titles in other scripts must not
// share one folder.
func TestHostileAndForeignTitles(t *testing.T) {
	a := testApp(t)
	chapter := testbook.Chapter(1, 300)
	chapter.Body += "<p>Before &#x9b;2J after.</p><h2>Part &#x9b;two</h2>"
	d, err := a.Prepare(AddOptions{Path: testbook.EPUB(t, "Evil&#x9b;2J", "A&#x9b;B", nil, chapter)})
	if err != nil {
		t.Fatal(err)
	}
	all := d.Title + d.Author
	for _, s := range d.Sections {
		all += s.Label + s.Text()
	}
	if strings.ContainsRune(all, '\u009b') || !strings.Contains(all, "2J") {
		t.Fatalf("%q", all)
	}
	first, err := a.Prepare(AddOptions{Path: testbook.EPUB(t, "Война", "A", nil, testbook.Chapter(1, 300))})
	if err != nil {
		t.Fatal(err)
	}
	second, err := a.Prepare(AddOptions{Path: testbook.EPUB(t, "こころ", "A", nil, testbook.Chapter(1, 300))})
	if err != nil {
		t.Fatal(err)
	}
	if first.Slug == second.Slug || !strings.HasPrefix(first.Slug, "book-") {
		t.Fatal(first.Slug, second.Slug)
	}
}

func TestInstallSkillKeepsTheOldOne(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home) // Windows
	path, backup, err := InstallSkill()
	if err != nil || backup != "" {
		t.Fatal(backup, err)
	}
	if err := os.WriteFile(path, []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, backup, err = InstallSkill(); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(backup); string(data) != "mine" {
		t.Fatalf("%q", data)
	}
	if _, backup, _ = InstallSkill(); backup != "" {
		t.Fatal("nothing to keep the second time")
	}
}

// Turning recaps off must not silently turn name reminders off too.
func TestRecapsOffStillAsksForNames(t *testing.T) {
	a := testApp(t)
	d, err := a.Prepare(AddOptions{Path: testbook.File(t, "b.txt", "Mira looked up. The old lintel sagged badly. Then she left.\n")})
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := a.Save(d)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		recaps             string
		names              bool
		glossOnly, noRecap bool
	}{
		{"after", true, false, false},
		{"after", false, false, false},
		{"off", true, false, true},
		{"off", false, true, true},
	} {
		a.Config.Recaps, a.Config.Names = c.recaps, c.names
		o, err := a.RunOptions(b, RunFlags{Engine: "demo", Retries: -1})
		if err != nil {
			t.Fatal(err)
		}
		if o.GlossOnly != c.glossOnly || o.Prompt.NoRecap != c.noRecap {
			t.Errorf("recaps %s, names %v: words only %v, no recap %v", c.recaps, c.names, o.GlossOnly, o.Prompt.NoRecap)
		}
	}
}

func TestCleanPathDecodesFileLinks(t *testing.T) {
	for in, want := range map[string]string{
		"file:///b/caf%C3%A9%20%281%29.txt": "/b/café (1).txt",
		"'file:///b/a%20b.epub'":            "/b/a b.epub",
		"file:///b/100%.epub":               "/b/100%.epub",
		"/b/50%25.epub":                     "/b/50%25.epub", // a plain path is left as it is
	} {
		if got := CleanPath(in); got != want {
			t.Errorf("CleanPath(%q) = %q, want %q", in, got, want)
		}
	}
}
