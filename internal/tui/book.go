package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/andiahmadysp/glossa/internal/app"
	"github.com/andiahmadysp/glossa/internal/book"
	"github.com/andiahmadysp/glossa/internal/epub"
	"github.com/andiahmadysp/glossa/internal/prompt"
	"github.com/andiahmadysp/glossa/internal/run"
)

type action struct {
	label string
	note  string
	do    func(m *Model) tea.Cmd
}

// bookScreen is one book and what can be done with it.
type bookScreen struct {
	book    *book.Book
	sum     book.Summary
	actions []action
	cursor  int
	err     error
}

func (s *bookScreen) built() string {
	return filepath.Join(s.book.OutDir(), epub.FileName(s.sum.Meta.Title))
}

func (s *bookScreen) focus(m *Model) tea.Cmd {
	if !s.book.Exists() {
		return m.pop()
	}
	s.sum, s.err = s.book.Summary()
	if s.err != nil {
		return m.fail(s.err)
	}
	s.actions = s.menu(m)
	s.cursor = min(s.cursor, len(s.actions)-1)
	return nil
}

func (s *bookScreen) menu(m *Model) []action {
	var out []action
	p := s.sum.Progress()
	b := s.book
	processing := func(ids []string, f app.RunFlags) func(*Model) tea.Cmd {
		return func(m *Model) tea.Cmd { return m.startRun(b, ids, f) }
	}
	defaults := app.RunFlags{Retries: -1}
	if m.busy(b) {
		out = append(out, action{label: "Watch the run", do: func(m *Model) tea.Cmd { return m.push(&runScreen{}) }})
	} else if p.Pending > 0 {
		ids, err := run.Pending(b, false, 0)
		if err == nil {
			estimate := about(run.Estimate(s.sum, ids, m.app.Config.Parallel))
			if tokens := run.EstimateTokens(s.sum, ids); tokens > 0 {
				estimate += ", " + kilo(tokens) + " tokens"
			}
			label := fmt.Sprintf("Process %s", plural(len(ids), "section"))
			if p.Done+p.Flagged > 0 {
				label = fmt.Sprintf("Process the remaining %s", plural(len(ids), "section"))
			}
			out = append(out, action{label: label, note: estimate, do: processing(ids, defaults)})
			if len(ids) > 3 {
				out = append(out, action{label: "Try 3 sections first", note: "to judge the style", do: processing(ids[:3], defaults)})
			}
		}
	}
	if p.Done+p.Flagged > 0 {
		out = append(out, action{label: "Build the EPUB", do: func(m *Model) tea.Cmd { return m.build(b) }})
		if _, err := os.Stat(s.built()); err == nil {
			out = append(out, action{label: "Open the EPUB", do: func(m *Model) tea.Cmd { return m.openBuilt(b) }})
		}
		out = append(out,
			action{label: "Read recaps and words", do: func(m *Model) tea.Cmd { return m.push(&review{book: b}) }},
			action{label: "Export words to Anki", do: func(m *Model) tea.Cmd {
				path, n, err := m.app.Anki(b, "")
				if err != nil {
					return m.fail(err)
				}
				return m.push(&done{title: "Anki cards written", subject: s.sum.Meta.Title, path: path,
					details: plural(n, "card") + ". In Anki choose File, Import, and pick this file."})
			}})
	}
	out = append(out, action{label: "Reading options", note: "recaps, names, underlines",
		do: func(m *Model) tea.Cmd { return m.push(&settings{reading: true}) }})
	if !m.busy(b) && p.Flagged > 0 {
		var ids []string
		for _, sec := range s.sum.Sections {
			if s.sum.State.Status(sec.ID) == book.Flagged {
				ids = append(ids, sec.ID)
			}
		}
		verb := "need"
		if len(ids) == 1 {
			verb = "needs"
		}
		out = append(out, action{label: fmt.Sprintf("Redo %s that %s a look", plural(len(ids), "section"), verb), do: processing(ids, defaults)})
	}
	if !m.busy(b) {
		out = append(out, action{label: "Change the cover", do: func(m *Model) tea.Cmd {
			return m.push(newFilePrompt("Change the cover", "A JPG, PNG, GIF or WebP picture, or an EPUB whose cover you want.",
				func(m *Model, path string) (string, error) {
					return "Cover set. Build the EPUB again to see it", m.app.SetCover(b, path)
				}))
		}})
		if app.NeedsSource(b, s.sum.Meta) {
			out = append(out, action{label: "Use the original EPUB", note: "for the publisher's layout and pictures", do: func(m *Model) tea.Cmd {
				return m.push(newFilePrompt("Use the original EPUB",
					"The .epub this book was added from, not one that glossa built. Its layout, pictures and details are then kept in what you build.",
					func(m *Model, path string) (string, error) {
						found, err := m.app.Attach(b, path)
						if err != nil {
							return "", err
						}
						return fmt.Sprintf("Original added, %d of %d paragraphs found. Build again to see it", found.Found, found.Total), nil
					}))
			}})
		}
		if ids, err := run.Outdated(b, false, 0); err == nil && len(ids) > 0 {
			out = append(out, action{label: fmt.Sprintf("Mark words again in %s", plural(len(ids), "section")),
				note: "the rules improved since", do: processing(ids, app.RunFlags{Retries: -1, Regloss: true})})
		}
		if used := s.sum.Meta.Engine; used != "" && used != m.app.Config.Engine {
			out = append(out, action{label: "Switch this book to " + m.app.Config.Engine, note: "it uses " + used, do: func(m *Model) tea.Cmd {
				if _, err := m.app.RememberEngine(b, m.app.Config.Engine); err != nil {
					return m.fail(err)
				}
				return s.focus(m)
			}})
		}
		out = append(out, action{label: "Remove this book", do: func(m *Model) tea.Cmd {
			m.confirm(fmt.Sprintf("Remove %s and everything made for it, including built files? This cannot be undone.", s.sum.Meta.Title),
				func(m *Model) tea.Cmd {
					if err := m.app.Remove(b); err != nil {
						return m.fail(err)
					}
					return m.pop()
				})
			return nil
		}})
	}
	return out
}

func (s *bookScreen) update(m *Model, msg tea.Msg) tea.Cmd {
	key, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return nil
	}
	switch key.String() {
	case "up", "k":
		s.cursor = max(0, s.cursor-1)
	case "down", "j":
		s.cursor = min(len(s.actions)-1, s.cursor+1)
	case "enter", "right":
		if s.cursor >= 0 && s.cursor < len(s.actions) {
			cmd := s.actions[s.cursor].do(m)
			if m.top() == s && m.ask == nil {
				note, isBad := m.note, m.noteBad
				s.focus(m)
				m.note, m.noteBad = note, isBad
			}
			return cmd
		}
	case "esc", "left", "q":
		return m.pop()
	}
	return nil
}

func (s *bookScreen) hints(*Model) []hint {
	return []hint{{"enter", "choose"}, {"esc", "back"}, {"?", "keys"}}
}

func (s *bookScreen) view(m *Model, width, height int) string {
	if s.err != nil {
		return bad.Render(fit(s.err.Error(), width))
	}
	meta, p := s.sum.Meta, s.sum.Progress()
	out := []string{bold.Render(fit(meta.Title, width))}
	if meta.Author != "" {
		out = append(out, dim.Render(fit(meta.Author, width)))
	}
	cells := cellsOf(s.sum)
	if m.busy(s.book) {
		cells = m.job.cells
	}
	count := fmt.Sprintf("%d of %d sections", p.Done+p.Flagged, p.Total)
	out = append(out, "", edge(cells, min(width-len(count)-2, 60), false)+"  "+count,
		dim.Render(fit(fmt.Sprintf("%s words, help in %s", number(s.sum.Words), prompt.LangName(meta.Lang)), width)), "")
	for i, a := range s.actions {
		line := a.label
		if a.note != "" {
			line = pad(a.label, max(34, len(a.label))) + "  " + dim.Render(a.note)
		}
		out = append(out, row(i == s.cursor, line))
	}
	var flagged []string
	for _, sec := range s.sum.Sections {
		if s.sum.State.Status(sec.ID) == book.Flagged {
			issue := issues(s.sum.State.Sections[sec.ID].Issues)
			flagged = append(flagged, fit(dim.Render(pad(sec.ID, 6))+pad(sec.Label, 24)+"  "+warn.Render(issue), width))
		}
	}
	if room := height - len(out) - 2; len(flagged) > 0 && room > 1 {
		out = append(out, "", "To check")
		if len(flagged) > room-1 {
			flagged = append(flagged[:room-2], dim.Render(fmt.Sprintf("and %d more", len(flagged)-room+2)))
		}
		out = append(out, flagged...)
	}
	return strings.Join(out, "\n")
}

// issues joins the findings about a recap for reading.
func issues(list []string) string {
	plain := make([]string, len(list))
	for i, s := range list {
		plain[i] = strings.TrimPrefix(strings.TrimPrefix(s, "error: "), "warn: ")
	}
	return "Recap " + strings.Join(plain, "; ")
}

// short replaces the home folder with ~.
func short(path string) string {
	if home, err := os.UserHomeDir(); err == nil {
		if rest, ok := strings.CutPrefix(path, home+string(filepath.Separator)); ok {
			return "~" + string(filepath.Separator) + rest
		}
	}
	return path
}

// build writes the EPUB of a book and shows what came out.
func (m *Model) build(b *book.Book) tea.Cmd {
	st, err := m.app.Build(b, "")
	if err != nil {
		return m.fail(err)
	}
	meta, err := b.Meta()
	if err != nil {
		return m.fail(err)
	}
	d := &done{title: "EPUB built", subject: meta.Title, path: st.Path, openable: true,
		details: strings.Join([]string{plural(st.Recaps, "recap"), plural(st.Words, "word"),
			plural(st.Sentences, "sentence"), plural(st.Names, "name")}, ", ")}
	if st.MissingRecaps > 0 {
		d.warnings = append(d.warnings, plural(st.MissingRecaps, "section")+" without a recap yet.")
	}
	if st.Unplaced > 0 {
		d.warnings = append(d.warnings, plural(st.Unplaced, "paragraph")+" not found in the original file, so without notes.")
	}
	cmd := m.push(d)
	if m.app.Config.OpenAfter {
		if err := app.Open(st.Path); err != nil {
			return m.fail(err)
		}
		m.say("Opened in your reading app")
	}
	return cmd
}

func (m *Model) openBuilt(b *book.Book) tea.Cmd {
	meta, err := b.Meta()
	if err != nil {
		return m.fail(err)
	}
	path := filepath.Join(b.OutDir(), epub.FileName(meta.Title))
	if _, err := os.Stat(path); err != nil {
		return m.say("Build the EPUB first")
	}
	if err := app.Open(path); err != nil {
		return m.fail(err)
	}
	return m.say("Opened " + short(path))
}
