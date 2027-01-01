package tui

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/andiahmadysp/glossa/internal/app"
	"github.com/andiahmadysp/glossa/internal/book"
	"github.com/andiahmadysp/glossa/internal/config"
	"github.com/andiahmadysp/glossa/internal/run"
	"github.com/andiahmadysp/glossa/internal/testbook"
	"github.com/andiahmadysp/glossa/internal/update"
)

func key(s string) tea.KeyPressMsg {
	codes := map[string]rune{"up": tea.KeyUp, "down": tea.KeyDown, "left": tea.KeyLeft, "right": tea.KeyRight,
		"enter": tea.KeyEnter, "esc": tea.KeyEscape, "backspace": tea.KeyBackspace, "space": tea.KeySpace}
	if c, ok := codes[s]; ok {
		return tea.KeyPressMsg{Code: c}
	}
	return tea.KeyPressMsg{Code: []rune(s)[0], Text: s}
}

func newTest(t *testing.T) (*Model, *book.Book) {
	t.Helper()
	t.Setenv("GLOSSA_CONFIG", filepath.Join(t.TempDir(), "c.json"))
	t.Setenv("GLOSSA_HOME", "")
	t.Setenv("GLOSSA_ENGINE", "demo")
	t.Setenv("GLOSSA_DEMO_FAST", "1")
	c := config.Default()
	c.Library, c.Language = t.TempDir(), "id"
	a := app.App{Config: c}
	// long words, so that the demo engine has something to mark
	chapter := func(n int) testbook.Doc {
		d := testbook.Chapter(n, 500)
		d.Body += "<p>Notwithstanding the extraordinary circumstances, Margaret remained imperturbable.</p>"
		return d
	}
	d, err := a.Prepare(app.AddOptions{Path: testbook.EPUB(t, "A Very Long Title That Has To Be Cut Somewhere On A Narrow Screen", "Author",
		nil, chapter(1), chapter(2), chapter(3))})
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := a.Save(d)
	if err != nil {
		t.Fatal(err)
	}
	m := newModel(a)
	m.stack = []screen{&library{}}
	m.focusTop()
	return m, b
}

// withTool puts a stand in for the default AI tool on PATH. It is looked up, never run.
func withTool(t *testing.T) {
	t.Helper()
	name, dir := "claude", t.TempDir()
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if err := os.WriteFile(filepath.Join(dir, name), nil, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// send delivers a message and then runs the commands it leads to, except timers.
func send(t *testing.T, m *Model, msg tea.Msg) {
	t.Helper()
	m.Update(msg)
}

func keys(t *testing.T, m *Model, list ...string) {
	t.Helper()
	for _, k := range list {
		send(t, m, key(k))
	}
}

// drain feeds run events to the model until the run ends.
func drain(t *testing.T, m *Model) {
	t.Helper()
	for m.running() {
		e, ok := <-m.job.run.Events
		send(t, m, eventMsg{m.job, e, ok})
		fits(t, m)
	}
}

func view(m *Model) string { return m.View().Content }

// fits checks every line against the window, at the current size.
func fits(t *testing.T, m *Model) {
	t.Helper()
	lines := strings.Split(view(m), "\n")
	for _, l := range lines {
		if w := lipgloss.Width(l); w > m.width {
			t.Fatalf("line of %d columns in a %d column window: %q", w, m.width, l)
		}
	}
	if m.height >= 12 && len(lines) > m.height {
		t.Fatalf("%d lines in a window of %d:\n%s", len(lines), m.height, view(m))
	}
}

func shows(t *testing.T, m *Model, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if !strings.Contains(view(m), p) {
			t.Fatalf("missing %q in:\n%s", p, view(m))
		}
	}
}

var sizes = [][2]int{{120, 40}, {80, 24}, {50, 16}, {30, 12}, {20, 8}}

func everySize(t *testing.T, m *Model) {
	t.Helper()
	w, h := m.width, m.height
	for _, s := range sizes {
		send(t, m, tea.WindowSizeMsg{Width: s[0], Height: s[1]})
		fits(t, m)
	}
	send(t, m, tea.WindowSizeMsg{Width: w, Height: h})
}

func TestEveryScreenFits(t *testing.T) {
	m, b := newTest(t)
	everySize(t, m)
	shows(t, m, "Your books", "not started")

	keys(t, m, "enter")
	everySize(t, m)
	shows(t, m, "Process 3 sections", "Remove this book")
	keys(t, m, "esc")

	keys(t, m, "s")
	everySize(t, m)
	for range len(config.Settings) + 2 {
		keys(t, m, "down")
		fits(t, m)
	}
	keys(t, m, "esc", "?")
	everySize(t, m)
	keys(t, m, "x", "/")
	everySize(t, m)
	shows(t, m, "Go to")
	keys(t, m, "k", "n", "o", "w", "n", "enter")
	everySize(t, m)
	shows(t, m, "Known words")
	keys(t, m, "a", "x", "y", "enter")
	shows(t, m, "Added 1 word")
	keys(t, m, "esc", "a")
	everySize(t, m)
	keys(t, m, "esc")
	m.push(&doctor{})
	everySize(t, m)
	keys(t, m, "esc")
	withTool(t) // setup only lets an installed tool be chosen, and a CI machine has none
	m.push(newSetup(m))
	for range 5 {
		everySize(t, m)
		keys(t, m, "enter")
	}
	if !config.Default().Sentences || len(m.stack) != 1 {
		t.Fatalf("setup should end at the library: %d screens", len(m.stack))
	}
	_ = b
}

func TestRunReviewAndBuild(t *testing.T) {
	m, b := newTest(t)
	keys(t, m, "enter", "enter") // open the book, process it
	if !m.running() {
		t.Fatalf("no run started:\n%s", view(m))
	}
	everySize(t, m)
	keys(t, m, "p")
	shows(t, m, "paused", "resume")
	keys(t, m, "p", "esc", "esc")
	shows(t, m, "processing")
	keys(t, m, "enter") // back to the run
	drain(t, m)
	shows(t, m, "Finished 3 sections", "build EPUB")
	everySize(t, m)

	keys(t, m, "b")
	shows(t, m, "EPUB built")
	keys(t, m, "esc", "r")
	everySize(t, m)
	shows(t, m, "1 of 3")
	keys(t, m, "right")
	shows(t, m, "2 of 3")
	keys(t, m, "left", "k")
	shows(t, m, "known, not marked")
	keys(t, m, "k", "e")
	keys(t, m, "backspace", "!", "enter", "enter")
	g, err := b.Glossary()
	if err != nil {
		t.Fatal(err)
	}
	if len(g.Words) == 0 {
		t.Fatal("the demo should have marked words")
	}
	before := len(g.Words)
	keys(t, m, "d", "y")
	if g, _ = b.Glossary(); len(g.Words) != before-1 {
		t.Fatalf("delete: %d words, had %d", len(g.Words), before)
	}
	keys(t, m, "r", "y")
	shows(t, m, "Not processed yet")
	if ids, _ := run.Pending(b, false, 0); len(ids) != 1 {
		t.Fatal(ids)
	}
}

func TestQuitAsksWhileRunning(t *testing.T) {
	t.Setenv("GLOSSA_DEMO_FAST", "")
	m, _ := newTest(t)
	t.Setenv("GLOSSA_DEMO_FAST", "")
	keys(t, m, "enter", "enter", "esc", "esc", "q")
	shows(t, m, "Stop it and quit?")
	keys(t, m, "n")
	if !m.running() || m.quit {
		t.Fatal("saying no must keep running")
	}
	keys(t, m, "q", "y")
	drain(t, m)
	if !m.quit || m.job.summary.Reason != run.Stopped {
		t.Fatalf("%+v", m.job.summary)
	}
}

func TestSettingsSaveAtOnce(t *testing.T) {
	m, _ := newTest(t)
	keys(t, m, "s", "right")
	c, exists, err := config.Load()
	if err != nil || !exists || c.Language == "id" {
		t.Fatal(c.Language, exists, err)
	}
	keys(t, m, "p", "a", "r", "a", "l", "l", "right")
	if c, _, _ = config.Load(); c.Parallel != 4 {
		t.Fatal(c.Parallel)
	}
	keys(t, m, "esc", "esc")
	if len(m.stack) != 1 {
		t.Fatal("esc should clear the search, then leave")
	}
}

func TestInput(t *testing.T) {
	in := newInput("", "placeholder")
	for _, k := range []string{"a", "b", "left", "c", "space", "backspace"} {
		in.key(key(k))
	}
	in.insert("x\ny")
	if in.String() != "acx yb" {
		t.Fatalf("%q", in.String())
	}
	for _, w := range []int{4, 10, 40} {
		long := newInput(strings.Repeat("word ", 20), "")
		if lipgloss.Width(long.view(w)) > w {
			t.Fatalf("width %d: %q", w, long.view(w))
		}
	}
}

func TestEdge(t *testing.T) {
	cells := make([]cell, 100)
	cells[99] = flaggedCell
	if got := lipgloss.Width(edge(cells, 20, false)); got != 20 {
		t.Fatal(got)
	}
	if got := lipgloss.Width(edge(cells[:3], 20, false)); got != 3 {
		t.Fatal("a short book has a short edge:", got)
	}
}

// choose moves the cursor of the book screen to an action and takes it.
func choose(t *testing.T, m *Model, label string) {
	t.Helper()
	for range 20 {
		keys(t, m, "up")
	}
	for range 20 {
		if strings.Contains(ansi.Strip(view(m)), "› "+label) {
			keys(t, m, "enter")
			return
		}
		keys(t, m, "down")
	}
	t.Fatalf("no action %q in:\n%s", label, view(m))
}

func TestOriginalFileAndCover(t *testing.T) {
	m, b := newTest(t)
	meta, err := b.Meta()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(b.SourcePath()); err != nil {
		t.Fatal(err)
	}
	keys(t, m, "enter")
	choose(t, m, "Use the original EPUB")
	everySize(t, m)
	send(t, m, tea.PasteMsg{Content: filepath.Join(t.TempDir(), "gone.epub")})
	shows(t, m, "Use the original EPUB", "gone.epub") // still here, with the reason
	send(t, m, tea.PasteMsg{Content: meta.Source})
	shows(t, m, "Original added", "Change the cover")
	if !b.HasSource() || strings.Contains(view(m), "Use the original EPUB") {
		t.Fatalf("not attached:\n%s", view(m))
	}
	choose(t, m, "Change the cover")
	everySize(t, m)
	send(t, m, tea.PasteMsg{Content: testbook.File(t, "c.png", "\x89PNG\r\n\x1a\n")})
	shows(t, m, "Cover set")
	if _, ext := b.Cover(); ext != "png" {
		t.Fatal("cover not saved")
	}
}

func TestPickFromDownloads(t *testing.T) {
	m, _ := newTest(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	downloads := filepath.Join(home, "Downloads")
	if err := os.Mkdir(downloads, 0o755); err != nil {
		t.Fatal(err)
	}
	for i, name := range []string{"older.epub", "newer.epub", "notes.txt"} {
		data, err := os.ReadFile(testbook.EPUB(t, name, "A", nil, testbook.Chapter(1, 300)))
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(downloads, name)
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
		at := time.Date(2026, 1, 1+i, 0, 0, 0, 0, time.UTC)
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
	}
	_, cmd := m.Update(key("a"))
	if cmd == nil {
		t.Fatal("the folder is not read")
	}
	send(t, m, cmd())
	shows(t, m, "Newest in Downloads", "newer.epub", "older.epub")
	if strings.Contains(view(m), "notes.txt") {
		t.Fatalf("lists other files:\n%s", view(m))
	}
	everySize(t, m)
	send(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	keys(t, m, "down")
	_, cmd = m.Update(key("enter"))
	if cmd == nil {
		t.Fatal("nothing read")
	}
	send(t, m, cmd())
	shows(t, m, "older.epub", "1 section")
}

// What the book shows can be changed from the book itself.
func TestReadingOptionsFromTheBook(t *testing.T) {
	m, _ := newTest(t)
	keys(t, m, "enter")
	s := m.top().(*bookScreen)
	s.cursor = slices.IndexFunc(s.actions, func(a action) bool { return a.label == "Reading options" })
	if s.cursor < 0 {
		t.Fatalf("no such action:\n%s", view(m))
	}
	keys(t, m, "enter")
	everySize(t, m)
	shows(t, m, "Reading options", "Name reminders", "Recaps", "next time you build")
	for _, other := range []string{"Your language", "Engine", "Library folder"} {
		if strings.Contains(view(m), other) {
			t.Errorf("%q does not belong here:\n%s", other, view(m))
		}
	}
	for _, st := range m.top().(*settings).shown() {
		if st.Key == "names" {
			break
		}
		keys(t, m, "down")
	}
	keys(t, m, "right")
	if c, _, err := config.Load(); err != nil || c.Names {
		t.Fatal("names not turned off:", err)
	}
	keys(t, m, "esc")
	shows(t, m, "Reading options")
}

// A newer release is mentioned on the library, and can be installed from there.
func TestUpdateNotice(t *testing.T) {
	m, _ := newTest(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/releases/latest" {
			http.Redirect(w, r, "/releases/tag/v0.2.0", http.StatusFound)
			return
		}
		http.NotFound(w, r)
	}))
	was := update.GitHub
	update.GitHub = update.Source{Base: server.URL, Exe: filepath.Join(t.TempDir(), "glossa")}
	t.Cleanup(func() { server.Close(); update.GitHub = was })
	for _, name := range []string{"CI", "NO_UPDATE_NOTIFIER", "GLOSSA_NO_UPDATE_NOTIFIER"} {
		t.Setenv(name, "")
	}
	// run delivers the message a command produces, as the program would
	run := func(msg tea.Msg) {
		t.Helper()
		if _, cmd := m.Update(msg); cmd != nil {
			m.Update(cmd())
		}
	}

	m.app.Version = "dev"
	if m.lookForUpdate() != nil {
		t.Fatal("a build from source is not checked")
	}
	m.app.Version = "0.1.0"
	m.Update(m.lookForUpdate()())
	everySize(t, m)
	shows(t, m, "glossa 0.2.0 is out. Press u to update.")

	run(key("u"))
	everySize(t, m)
	shows(t, m, "Update glossa", "You have 0.1.0", "0.2.0 is out", "enter")
	run(key("enter"))
	everySize(t, m)
	shows(t, m, "checksums.txt") // the stand-in has no files: the failure is said, nothing breaks

	m.Update(installedMsg{tag: "v0.2.0"})
	shows(t, m, "Updated to 0.2.0", "start glossa again")
	keys(t, m, "esc")
	if strings.Contains(view(m), "Press u to update") {
		t.Errorf("already updated:\n%s", view(m))
	}

	m.app.Config.UpdateCheck = false
	if m.lookForUpdate() != nil {
		t.Error("turned off")
	}
}

func TestKnownWordsMayBeSeparatedByCommas(t *testing.T) {
	m, _ := newTest(t)
	m.push(&knownScreen{})
	keys(t, m, "a")
	send(t, m, tea.PasteMsg{Content: "lintel, sojourner,conjecture"})
	keys(t, m, "enter")
	shows(t, m, "Added 3 words")
}

func TestBrokenSettingsAreNotOverwritten(t *testing.T) {
	m, _ := newTest(t)
	if err := os.WriteFile(config.Path(), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	s, _ := config.Find("names")
	m.set(s, "off")
	if data, err := os.ReadFile(config.Path()); err != nil || string(data) != "{" {
		t.Fatalf("%q %v", data, err)
	}
	shows(t, m, "glossa config reset")
}

func TestAddAsksBeforeDroppingFinishedWork(t *testing.T) {
	m, b := newTest(t)
	st, err := b.State()
	if err != nil {
		t.Fatal(err)
	}
	st.Entry("s001").Status = book.Done
	if err := b.SaveState(st); err != nil {
		t.Fatal(err)
	}
	// another file that happens to carry the same title
	meta, err := b.Meta()
	if err != nil {
		t.Fatal(err)
	}
	other := testbook.EPUB(t, meta.Title, "Someone Else", nil, testbook.Doc{Name: "a.xhtml", Body: "<h1>Other</h1><p>Nothing alike. " + testbook.Words(900) + "</p>"})
	add := newAdd(other)
	cmd := m.push(add)
	send(t, m, cmd())
	keys(t, m, "enter")
	shows(t, m, "finished work of 1 section")
	keys(t, m, "n")
	if st, _ = b.State(); st.Status("s001") != book.Done {
		t.Fatal("work dropped without a yes")
	}
	keys(t, m, "enter", "y")
	if st, _ = b.State(); st.Status("s001") == book.Done {
		t.Fatal("yes should replace the book")
	}
}

// onlyTool leaves one stand in AI tool on PATH.
func onlyTool(t *testing.T, name string) {
	t.Helper()
	dir := t.TempDir()
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if err := os.WriteFile(filepath.Join(dir, name), nil, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
}

func TestSetupStartsOnAToolThatCanBeChosen(t *testing.T) {
	m, _ := newTest(t)
	onlyTool(t, "codex") // the default, claude, is not there
	m.push(newSetup(m))
	keys(t, m, "enter", "enter")
	shows(t, m, "Which language")
}

func TestSetupKeepsYourOwnCommand(t *testing.T) {
	m, _ := newTest(t)
	withTool(t)
	m.app.Config.Engine, m.app.Config.Command = "custom", "my-tool"
	m.push(newSetup(m))
	keys(t, m, "enter", "enter")
	shows(t, m, "Which language")
	if got := m.stack[len(m.stack)-1].(*setup).cfg.Engine; got != "custom" {
		t.Fatalf("engine became %q", got)
	}
}

func TestSkippedSetupStaysSkipped(t *testing.T) {
	m, _ := newTest(t)
	m.push(newSetup(m))
	keys(t, m, "esc")
	if _, exists, err := config.Load(); err != nil || !exists {
		t.Fatalf("settings not written: %v %v", exists, err)
	}
}

func TestNoHiddenKeyDuringARun(t *testing.T) {
	m, _ := newTest(t)
	t.Setenv("GLOSSA_DEMO_FAST", "")
	keys(t, m, "enter", "enter")
	keys(t, m, "w")
	if strings.Contains(view(m), "does not wait yet") {
		t.Fatal(view(m))
	}
	keys(t, m, "esc", "esc", "q", "y")
	drain(t, m)
}

func TestFinishedBookBuildsOnEnter(t *testing.T) {
	m, b := newTest(t)
	keys(t, m, "enter", "enter") // open the book, process it
	drain(t, m)
	keys(t, m, "esc", "esc")
	if err := os.Remove(b.SourcePath()); err != nil { // a book from an older glossa
		t.Fatal(err)
	}
	keys(t, m, "enter", "enter") // open it again, take what is first
	everySize(t, m)
	shows(t, m, "EPUB built", "3 recaps", ".epub", "Open it", "Done")
	if strings.Contains(view(m), "original EPUB") {
		t.Fatalf("nagging:\n%s", view(m))
	}
	choose(t, m, "Done")
	shows(t, m, "Use the original EPUB")

	choose(t, m, "Export words to Anki")
	everySize(t, m)
	shows(t, m, "Anki cards written", "File, Import", "Done")
	keys(t, m, "esc")
	shows(t, m, "Build the EPUB")
}

func TestPaletteHasNoRunBeforeOne(t *testing.T) {
	m, _ := newTest(t)
	keys(t, m, "/")
	if strings.Contains(view(m), "Watch the run") {
		t.Fatal(view(m))
	}
}

func TestSettingsShowUnits(t *testing.T) {
	m, _ := newTest(t)
	keys(t, m, "s", "u", "s", "a", "g", "e")
	shows(t, m, "Stop at usage", "95%")
}
