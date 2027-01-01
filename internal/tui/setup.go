package tui

import (
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/andiahmadysp/glossa/internal/app"
	"github.com/andiahmadysp/glossa/internal/config"
	"github.com/andiahmadysp/glossa/internal/engine"
)

const (
	stepWelcome = iota
	stepEngine
	stepLanguage
	stepWords
	stepBook
	steps = stepBook
)

// setup walks a new reader through the choices that matter, then the first book.
type setup struct {
	step int
	cfg  config.Config
	list chooser
	path input
}

func newSetup(m *Model) *setup {
	return &setup{cfg: m.app.Config, path: newInput("", "Drop a file here or type its path")}
}

func (s *setup) typing() bool { return s.step != stepWelcome }

// engineChoices lists installed tools first. Your own command is offered once one is set.
func engineChoices(cfg config.Config) []choice {
	var out []choice
	for _, e := range engine.All {
		if e.Name == "custom" && (cfg.Engine != "custom" || cfg.Command == "") {
			continue
		}
		o := choice{value: e.Name, label: e.Title, note: e.Note}
		if e.Program != "" && !engine.Installed(e.Name) {
			o.off, o.note = true, "not installed"
		}
		out = append(out, o)
	}
	slices.SortStableFunc(out, func(a, b choice) int {
		rank := func(c choice) int {
			if c.off {
				return 1
			}
			return 0
		}
		return rank(a) - rank(b)
	})
	return out
}

var wordChoices = []choice{
	{value: "all", label: "Anything hard", note: "upper intermediate readers and up"},
	{value: "advanced", label: "Advanced only", note: "what an advanced reader would stop at"},
	{value: "rare", label: "Rare only", note: "archaic and rare words"},
}

// sample shows what each level underlines.
func sample(level string, width int) []string {
	under := lipgloss.NewStyle().Underline(true)
	marked := map[string]int{"dint": 3, "conjecture": 2, "sojourner": 3, "discerned": 1, "lintel": 2, "weathered": 1}
	least := map[string]int{"all": 1, "advanced": 2, "rare": 3}[level]
	text := "By dint of much conjecture, the sojourner at last discerned the date cut into the weathered lintel."
	var out []string
	for _, line := range wrap(text, width) {
		words := strings.Fields(line)
		for i, w := range words {
			bare := strings.Trim(w, ",.")
			if marked[bare] >= least {
				words[i] = strings.Replace(w, bare, under.Render(bare), 1)
			}
		}
		out = append(out, strings.Join(words, " "))
	}
	return out
}

func (s *setup) enter(step int) {
	s.step = step
	switch step {
	case stepEngine:
		s.list = newChooser(engineChoices(s.cfg), s.cfg.Engine)
		if c, ok := s.list.selected(); ok && c.off {
			s.list.cursor = 0 // installed tools are first
		}
	case stepLanguage:
		s.list = newChooser(languageChoices(), s.cfg.Language)
	case stepWords:
		s.list = newChooser(wordChoices, s.cfg.Words)
	}
}

// finish saves the choices.
func (s *setup) finish(m *Model) error {
	if err := config.Save(s.cfg); err != nil {
		return err
	}
	m.app.Config = s.cfg
	return nil
}

func (s *setup) add(m *Model, path string) tea.Cmd {
	if err := s.finish(m); err != nil {
		return m.fail(err)
	}
	if path == "" {
		return m.pop()
	}
	return m.replace(newAdd(path))
}

func (s *setup) update(m *Model, msg tea.Msg) tea.Cmd {
	if paste, ok := msg.(tea.PasteMsg); ok && s.step == stepBook {
		return s.add(m, app.CleanPath(paste.Content))
	}
	key, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return nil
	}
	k := key.String()
	if k == "esc" {
		if s.step == stepWelcome {
			cmd := m.pop()
			if err := s.finish(m); err != nil { // saved, so that it is not asked again
				m.fail(err)
			}
			return cmd
		}
		s.enter(s.step - 1)
		return nil
	}
	switch s.step {
	case stepWelcome:
		if k == "enter" {
			s.enter(stepEngine)
		}
	case stepEngine:
		if k == "r" {
			s.enter(stepEngine)
			return nil
		}
		if v, ok := s.list.key(key, false); ok {
			if v != s.cfg.Engine {
				s.cfg.Engine, s.cfg.Model = v, ""
			}
			s.enter(stepLanguage)
		}
	case stepLanguage:
		if v, ok := s.list.key(key, true); ok {
			s.cfg.Language = v
			s.enter(stepWords)
		}
	case stepWords:
		if v, ok := s.list.key(key, false); ok {
			s.cfg.Words = v
			s.enter(stepBook)
		}
	case stepBook:
		if k == "enter" {
			return s.add(m, app.CleanPath(s.path.String()))
		}
		s.path.key(key)
	}
	return nil
}

func (s *setup) hints(*Model) []hint {
	switch s.step {
	case stepWelcome:
		return []hint{{"enter", "start"}, {"esc", "skip setup"}}
	case stepEngine:
		return []hint{{"enter", "choose"}, {"r", "check again"}, {"esc", "back"}}
	case stepLanguage:
		return []hint{{"enter", "choose"}, {"type", "to search"}, {"esc", "back"}}
	case stepBook:
		return []hint{{"enter", "read file, or skip when empty"}, {"esc", "back"}}
	}
	return []hint{{"enter", "choose"}, {"esc", "back"}}
}

func (s *setup) view(_ *Model, width, height int) string {
	width = min(width, 72)
	head := func(title string) []string {
		return []string{between(bold.Render(title), dim.Render(fmt.Sprintf("%d of %d", s.step, steps)), width), ""}
	}
	para := func(out []string, text string) []string { return append(out, wrap(text, width)...) }
	var out []string
	switch s.step {
	case stepWelcome:
		out = []string{bold.Render("Welcome to glossa"), ""}
		out = para(out, "glossa turns a book you own into an EPUB with quiet help: tap a hard word for its meaning, "+
			"and read a short recap at the end of each section, in your language.")
		out = append(out, "")
		out = para(out, "The original text stays as it is. An AI tool you are already signed in to does the language work, "+
			"so the text of each section is sent to that tool's provider. glossa itself collects nothing.")
	case stepEngine:
		out = head("Which AI tool do you use?")
		out = append(out, s.list.view(width, height-6)...)
		if !slices.ContainsFunc(s.list.choices, func(c choice) bool { return !c.off }) {
			out = append(out, "")
			for _, l := range wrap("None found. Install one and sign in, then press r. Claude Code: "+engine.All[0].Install, width) {
				out = append(out, warn.Render(l))
			}
		}
	case stepLanguage:
		out = head("Which language should the help be in?")
		out = append(out, s.list.view(width, height-2)...)
	case stepWords:
		out = head("Which words should be marked?")
		out = append(out, s.list.view(width, height-7)...)
		level := "all"
		if c, ok := s.list.selected(); ok {
			level = c.value
		}
		out = append(out, "")
		out = append(out, sample(level, width)...)
	case stepBook:
		out = head("Add your first book")
		out = append(out, s.path.view(width), "")
		for _, l := range wrap("EPUB or TXT, without DRM. Public domain books from Project Gutenberg work well for a first try. "+
			"Everything you chose here can be changed later in settings.", width) {
			out = append(out, dim.Render(l))
		}
	}
	return strings.Join(out, "\n")
}
