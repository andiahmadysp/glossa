// Package app holds what the command line and the terminal screens both do.
package app

import (
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/andiahmadysp/glossa/internal/book"
	"github.com/andiahmadysp/glossa/internal/config"
	"github.com/andiahmadysp/glossa/internal/engine"
	"github.com/andiahmadysp/glossa/internal/epub"
	"github.com/andiahmadysp/glossa/internal/importer"
	"github.com/andiahmadysp/glossa/internal/prompt"
	"github.com/andiahmadysp/glossa/internal/run"
	"github.com/andiahmadysp/glossa/internal/sections"
	"github.com/andiahmadysp/glossa/internal/text"
)

// App is the settings and the library they point at.
type App struct {
	Config  config.Config
	Version string // of the running program, for the screens
}

// UpdateCache remembers the last look for a new version, beside the settings.
func (a App) UpdateCache() string { return filepath.Join(filepath.Dir(config.Path()), "update.json") }

// Library of books.
func (a App) Library() book.Library { return book.Library{Home: a.Config.LibraryDir()} }

// Find resolves a book argument.
func (a App) Find(arg string) (*book.Book, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	return a.Library().Find(config.Expand(arg), cwd)
}

// CleanPath turns what a terminal pastes when a file is dragged in (quotes, escaped spaces,
// file:// links) into a path.
func CleanPath(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && (s[0] == '\'' && s[len(s)-1] == '\'' || s[0] == '"' && s[len(s)-1] == '"') {
		s = s[1 : len(s)-1]
	}
	if rest, ok := strings.CutPrefix(s, "file://"); ok {
		if plain, err := url.PathUnescape(rest); err == nil {
			s = plain
		} else { // a lone % in a name nobody encoded
			s = strings.ReplaceAll(rest, "%20", " ")
		}
	}
	if runtime.GOOS != "windows" && strings.Contains(s, `\`) {
		if _, err := os.Stat(s); err != nil {
			var b strings.Builder
			escaped := false
			for _, r := range s {
				if r == '\\' && !escaped {
					escaped = true
					continue
				}
				escaped = false
				b.WriteRune(r)
			}
			s = b.String()
		}
	}
	return config.Expand(s)
}

// AddOptions describe a book to import.
type AddOptions struct {
	Path, Title, Author, Lang, Name string
	Target                          int
}

// Draft is a parsed and split book that has not been written yet.
type Draft struct {
	Title, Author, Slug, Lang, Source string
	Target                            int
	Sections                          []book.Section
	Report                            book.Report
	Words                             int
	Existing                          bool // a book with this name is already in the library
	Drops                             int  // finished sections of that book that this file would lose
	Root                              string

	cover     []byte
	coverExt  string
	info      *importer.Info
	authorSet bool
}

// Prepare reads and splits a file without writing anything.
func (a App) Prepare(o AddOptions) (*Draft, error) {
	path, err := filepath.Abs(CleanPath(o.Path))
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("no file at %s", path)
	}
	if err != nil {
		return nil, err
	}
	if info.IsDir() && !(isEPUB(path) && importer.IsFolder(path)) {
		return nil, fmt.Errorf("%s is a folder. Give an .epub or .txt file", path)
	}
	data, err := importer.Load(path, importer.Overrides{})
	if err != nil {
		return nil, err
	}
	if len(data.Blocks) == 0 {
		return nil, errors.New("nothing readable in that file")
	}
	title := o.Title
	if title == "" {
		name := data.Title
		if name == "" {
			name = strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
		}
		title = text.CleanTitle(name)
	}
	author := o.Author
	if author == "" {
		author = data.Author
	}
	title, author = text.Clean(title), text.Clean(author)
	name := o.Name
	if name == "" {
		name = title
	}
	// a title without Latin letters still gets its own folder
	slug := text.Slugify(name, "book-"+text.SHA1Hex(name)[:6])
	d := &Draft{Title: title, Author: author, Slug: slug, Source: path}
	d.Root = filepath.Join(a.Config.LibraryDir(), d.Slug)
	b := book.Open(d.Root)
	d.Existing = b.Exists()
	d.Lang = o.Lang
	d.Target = o.Target
	if d.Existing {
		meta, err := b.Meta()
		if err != nil {
			return nil, err
		}
		if d.Lang == "" {
			d.Lang = meta.Lang
		}
		if d.Target == 0 {
			d.Target = meta.TargetWords
		}
	}
	if d.Lang == "" {
		d.Lang = a.Config.Language
	}
	if d.Target == 0 {
		d.Target = a.Config.SectionSize
	}
	var overrides importer.Overrides
	if err := text.ReadJSON(b.OverridesPath(), &overrides); err != nil {
		return nil, err
	}
	if len(overrides.KeepFiles)+len(overrides.SkipFiles) > 0 {
		if data, err = importer.Load(path, overrides); err != nil {
			return nil, err
		}
	}
	secs, report, err := sections.Detect(data.Blocks, sections.Options{Target: d.Target, Boundaries: overrides.Boundaries, Contents: data.Contents})
	if err != nil {
		return nil, err
	}
	report.Skipped = append(report.Skipped, data.Skipped...)
	d.Sections, d.Report, d.cover, d.coverExt = secs, report, data.Cover, data.CoverExt
	d.authorSet = o.Author != ""
	if d.Existing {
		if d.Drops, err = dropped(b, secs); err != nil {
			return nil, err
		}
	}
	if isEPUB(path) {
		d.info = &data.Info
	}
	for _, s := range secs {
		d.Words += s.Words
	}
	return d, nil
}

// dropped counts the finished sections of b that secs has no unchanged copy of.
func dropped(b *book.Book, secs []book.Section) (int, error) {
	prev, err := b.Sections()
	if err != nil {
		return 0, err
	}
	state, err := b.State()
	if err != nil {
		return 0, err
	}
	kept := map[string]bool{}
	for _, s := range secs {
		kept[s.Anchor] = true
	}
	n := 0
	for _, s := range prev {
		if state.Status(s.ID) != book.Pending && !kept[s.Anchor] {
			n++
		}
	}
	return n, nil
}

// Save writes the draft. Importing a book again keeps the work on sections whose first
// paragraph did not change, and returns how many that was.
func (a App) Save(d *Draft) (*book.Book, int, error) {
	b := book.Open(d.Root)
	type old struct {
		recap string
		state book.SectionState
	}
	before := map[string]old{} // anchor to finished work
	oldIDs := map[string]string{}
	var story string
	var names []book.Name
	var meta book.Meta
	if b.Exists() {
		unlock, err := b.Lock()
		if err != nil {
			return nil, 0, err
		}
		defer unlock()
		if meta, err = b.Meta(); err != nil {
			return nil, 0, err
		}
		prev, err := b.Sections()
		if err != nil {
			return nil, 0, err
		}
		state, err := b.State()
		if err != nil {
			return nil, 0, err
		}
		if names, err = b.RecordedNames(); err != nil {
			return nil, 0, err
		}
		story = state.StorySoFar
		for _, s := range prev {
			oldIDs[s.ID] = s.Anchor
			if e := state.Sections[s.ID]; e != nil && e.Status != book.Pending && e.Status != "" {
				before[s.Anchor] = old{b.Recap(s.ID), *e}
			}
		}
	}
	if err := os.MkdirAll(d.Root, 0o755); err != nil {
		return nil, 0, err
	}
	wasAuthor, wasSet := meta.Author, meta.AuthorSet
	meta.Title, meta.Author, meta.Slug, meta.Lang, meta.Source, meta.TargetWords = d.Title, d.Author, d.Slug, d.Lang, d.Source, d.Target
	meta.Info = d.info
	meta.AuthorSet = d.authorSet || wasSet && d.Author == wasAuthor
	if meta.Created == "" {
		meta.Created = book.Now()
	}
	if meta.Credit == "" {
		meta.Credit = book.DefaultCredit
	}
	if err := b.SaveMeta(meta); err != nil {
		return nil, 0, err
	}
	if err := b.SaveSections(d.Sections, d.Report); err != nil {
		return nil, 0, err
	}
	if !meta.CoverSet {
		if err := b.SaveCover(d.cover, d.coverExt); err != nil {
			return nil, 0, err
		}
	}
	// keep the file itself: builds annotate it, and the original is often moved or deleted
	var err error
	if isEPUB(d.Source) {
		err = b.SaveSource(d.Source)
	} else if err = os.Remove(b.SourcePath()); errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	if err != nil {
		return nil, 0, err
	}
	if err := b.Init(); err != nil {
		return nil, 0, err
	}
	stale, err := filepath.Glob(filepath.Join(d.Root, "recaps", "*.md"))
	if err != nil {
		return nil, 0, err
	}
	for _, f := range stale {
		if err := os.Remove(f); err != nil {
			return nil, 0, err
		}
	}
	state := book.State{Sections: map[string]*book.SectionState{}}
	if len(before) > 0 {
		state.StorySoFar = story
	}
	kept := 0
	newIDs := map[string]string{} // anchor to new id
	for _, s := range d.Sections {
		newIDs[s.Anchor] = s.ID
		if w, ok := before[s.Anchor]; ok {
			if w.recap != "" {
				if err := b.SaveRecap(s.ID, w.recap); err != nil {
					return nil, 0, err
				}
			}
			entry := w.state
			state.Sections[s.ID] = &entry
			kept++
		}
	}
	if err := b.SaveState(state); err != nil {
		return nil, 0, err
	}
	// section ids may have moved: point sentences and names at their new sections
	if len(oldIDs) > 0 {
		g, err := b.Glossary()
		if err != nil {
			return nil, 0, err
		}
		g.Sentences = slices.DeleteFunc(g.Sentences, func(s book.Sentence) bool { return newIDs[oldIDs[s.Section]] == "" })
		for i := range g.Sentences {
			g.Sentences[i].Section = newIDs[oldIDs[g.Sentences[i].Section]]
		}
		if err := b.SaveGlossary(g); err != nil {
			return nil, 0, err
		}
		// a name whose section is gone is dated again from the text
		recorded := len(names) > 0
		names = slices.DeleteFunc(names, func(n book.Name) bool { return newIDs[oldIDs[n.Section]] == "" })
		for i := range names {
			names[i].Section = newIDs[oldIDs[names[i].Section]]
		}
		if recorded {
			if err := b.SaveNames(names); err != nil {
				return nil, 0, err
			}
		}
	}
	return b, kept, nil
}

// EngineName picks the engine: the flag, else the one earlier sections of the book used,
// else $GLOSSA_ENGINE, else the setting.
func (a App) EngineName(flag string, meta book.Meta) string {
	for _, name := range []string{flag, meta.Engine, os.Getenv("GLOSSA_ENGINE")} {
		if name != "" {
			return name
		}
	}
	return a.Config.Engine
}

// RunFlags override the settings for one run.
type RunFlags struct {
	Engine, Model, Effort    string
	Parallel, Retries        int // Retries below 0 means use the setting
	Timeout                  time.Duration
	StopAt                   int
	Wait, Regloss, GlossOnly bool
}

// engineCommand is what the custom engine runs: $GLOSSA_ENGINE_CMD, else the setting.
func (a App) engineCommand() string {
	if command := os.Getenv("GLOSSA_ENGINE_CMD"); command != "" {
		return command
	}
	return a.Config.Command
}

// RunOptions builds the options for a run over a book. It does not write anything.
func (a App) RunOptions(b *book.Book, f RunFlags) (run.Options, error) {
	var o run.Options
	meta, err := b.Meta()
	if err != nil {
		return o, err
	}
	name := a.EngineName(f.Engine, meta)
	e, err := engine.New(name, a.engineCommand())
	if err != nil {
		return o, err
	}
	if info, ok := engine.Lookup(name); ok && info.Program != "" && !engine.Installed(name) {
		return o, fmt.Errorf("%s is not installed (%q not found). Get it at %s or choose another engine", info.Title, info.Program, info.Install)
	}
	o = run.Options{Engine: e, Model: f.Model, Effort: f.Effort, Parallel: f.Parallel, Retries: f.Retries,
		Timeout: f.Timeout, StopAt: f.StopAt, Wait: f.Wait,
		Prompt: a.PromptOptions(meta.Lang)}
	o.GlossOnly = o.Prompt.GlossOnly || f.GlossOnly || f.Regloss
	if o.Model == "" {
		o.Model = a.Config.ModelFor(name)
	}
	if o.Effort == "" {
		o.Effort = a.Config.Effort
	}
	if o.Parallel <= 0 {
		o.Parallel = a.Config.Parallel
	}
	if o.Retries < 0 {
		o.Retries = a.Config.Retries
	}
	if o.Timeout <= 0 {
		o.Timeout = time.Duration(a.Config.Timeout) * time.Second
	}
	if o.StopAt <= 0 {
		o.StopAt = a.Config.StopAt
	}
	return o, nil
}

// PromptOptions turns the settings into what is asked of the engine for a book in one language.
func (a App) PromptOptions(lang string) prompt.Options {
	c, lib := a.Config, a.Library()
	noRecap := c.Recaps == epub.Off
	return prompt.Options{Lang: lang, Sentences: c.Sentences, IPA: c.IPA, Known: lib.Known(), Library: lib.Home,
		NoRecap: noRecap, GlossOnly: noRecap && !c.Names}
}

// RememberEngine records the engine a book was processed with, and reports the one it replaces.
func (a App) RememberEngine(b *book.Book, name string) (string, error) {
	meta, err := b.Meta()
	if err != nil || meta.Engine == name {
		return "", err
	}
	used := meta.Engine
	meta.Engine = name
	return used, b.SaveMeta(meta)
}

// BuildOptions turns the settings into EPUB options.
func (a App) BuildOptions() epub.Options {
	c := a.Config
	return epub.Options{Recaps: c.Recaps, Names: c.Names, Sentences: c.Sentences, WordList: c.WordList,
		IPA: c.IPA, MinLevel: c.MinLevel(), NoWords: c.Words == "off", Meanings: c.Meanings, Underline: c.Underline,
		Layout: c.Layout, Repeats: c.Repeats, Known: a.Library().Known()}
}

func isEPUB(path string) bool { return strings.EqualFold(filepath.Ext(path), ".epub") }

// Build writes the EPUB of a book.
func (a App) Build(b *book.Book, out string) (epub.Stats, error) {
	o := a.BuildOptions()
	if out != "" {
		o.Out = config.Expand(out)
	}
	return epub.Build(b, o)
}

// Reveal shows a file in the system's file manager.
func Reveal(path string) error {
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("open", "-R", path).Run()
	case "windows": // explorer reports failure even when it works
		return exec.Command("explorer", "/select,", path).Start()
	}
	return exec.Command("xdg-open", filepath.Dir(path)).Start()
}

// Open shows a file with the system's default app.
func Open(path string) error {
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("open", path).Run()
	case "windows":
		return exec.Command("rundll32", "url.dll,FileProtocolHandler", path).Run()
	}
	return exec.Command("xdg-open", path).Start()
}

// Redo sends sections back to pending and removes their recaps.
func (a App) Redo(b *book.Book, ids []string) error {
	unlock, err := b.Lock()
	if err != nil {
		return err
	}
	defer unlock()
	secs, err := b.Sections()
	if err != nil {
		return err
	}
	state, err := b.State()
	if err != nil {
		return err
	}
	for _, id := range ids {
		if _, _, err := book.Find(secs, id); err != nil {
			return err
		}
	}
	for _, id := range ids {
		if err := os.Remove(b.RecapPath(id)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		e := state.Entry(id)
		e.Status, e.Issues, e.Gist, e.Updated = book.Pending, nil, "", book.Now()
	}
	return b.SaveState(state)
}

// Remove deletes a book folder, including its built files. The caller confirms first.
func (a App) Remove(b *book.Book) error {
	unlock, err := b.Lock()
	if err != nil {
		return err
	}
	defer unlock()
	if !b.Exists() {
		return errors.New("that is not a book folder")
	}
	return os.RemoveAll(b.Root)
}
