// Package config holds the reader's settings. One table describes every setting, and the
// settings screen, `glossa config` and the documentation all come from it.
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/andiahmadysp/glossa/internal/engine"
	"github.com/andiahmadysp/glossa/internal/prompt"
	"github.com/andiahmadysp/glossa/internal/text"
)

// Config is the content of config.json.
type Config struct {
	Engine      string `json:"engine"`
	Model       string `json:"model"`
	Effort      string `json:"effort"`
	Command     string `json:"command,omitempty"`
	Language    string `json:"language"`
	Words       string `json:"words"`
	Meanings    string `json:"meanings"`
	Underline   string `json:"underline"`
	Sentences   bool   `json:"sentences"`
	Recaps      string `json:"recaps"`
	Names       bool   `json:"names"`
	WordList    string `json:"word_list"`
	IPA         bool   `json:"ipa"`
	Layout      string `json:"layout"`
	Repeats     string `json:"repeats"`
	Parallel    int    `json:"parallel"`
	Retries     int    `json:"retries"`
	Timeout     int    `json:"timeout"`
	StopAt      int    `json:"stop_at"`
	SectionSize int    `json:"section_size"`
	OpenAfter   bool   `json:"open_after_build"`
	Library     string `json:"library"`
	UpdateCheck bool   `json:"update_check"`
}

// Default settings.
func Default() Config {
	return Config{Engine: "claude", Language: SystemLanguage(), Words: "all", Meanings: "both", Underline: "dotted", Sentences: true, Recaps: "after",
		Names: true, WordList: "off", Layout: "original", Repeats: "all", Parallel: 3, Retries: 2, Timeout: 600, StopAt: 95, SectionSize: 3000,
		UpdateCheck: true}
}

// SystemLanguage guesses the reader's language from the locale, falling back to Indonesian,
// the language the built in style guide was tuned for.
func SystemLanguage() string {
	for _, env := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		v := os.Getenv(env)
		code, _, _ := strings.Cut(strings.ToLower(v), "_")
		code, _, _ = strings.Cut(code, ".")
		if code == "in" {
			code = "id"
		}
		if len(code) == 2 && code != "en" && slices.ContainsFunc(prompt.Languages, func(l prompt.Language) bool { return l.Code == code }) {
			return code
		}
	}
	return "id"
}

// Path of the settings file: $GLOSSA_CONFIG, else <config dir>/glossa/config.json.
func Path() string {
	if p := os.Getenv("GLOSSA_CONFIG"); p != "" {
		return p
	}
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		if runtime.GOOS == "windows" {
			dir, _ = os.UserConfigDir()
		} else {
			home, _ := os.UserHomeDir()
			dir = filepath.Join(home, ".config")
		}
	}
	return filepath.Join(dir, "glossa", "config.json")
}

// Load reads the settings. exists is false on first run. Values that are not valid fall back to defaults.
func Load() (c Config, exists bool, err error) {
	c = Default()
	p := Path()
	if _, e := os.Stat(p); errors.Is(e, fs.ErrNotExist) {
		return c, false, nil
	}
	if err := text.ReadJSON(p, &c); err != nil {
		return Default(), true, err
	}
	def := Default()
	for _, s := range Settings {
		if s.Set(&c, s.Get(c)) != nil {
			_ = s.Set(&c, s.Get(def))
		}
	}
	return c, true, nil
}

// Save writes the settings. A file that cannot be read is left alone: what the caller holds is
// the defaults, and writing them would throw away everything in it.
func Save(c Config) error {
	if _, _, err := Load(); err != nil {
		return fmt.Errorf("the settings file is broken and was not changed (%w). Fix it, or start over with: glossa config reset", err)
	}
	return text.WriteJSON(Path(), c)
}

// Reset replaces the settings file with the defaults, whatever is in it.
func Reset() error { return text.WriteJSON(Path(), Default()) }

// LibraryDir is the folder holding the books: $GLOSSA_HOME, else the setting, else ~/Glossa.
func (c Config) LibraryDir() string {
	if p := os.Getenv("GLOSSA_HOME"); p != "" {
		return Expand(p)
	}
	if c.Library != "" {
		return Expand(c.Library)
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Glossa")
}

// Expand resolves a leading ~.
func Expand(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		home, _ := os.UserHomeDir()
		return filepath.Join(home, strings.TrimPrefix(p[1:], "/"))
	}
	return p
}

// MinLevel is the lowest word level the "words" setting keeps.
func (c Config) MinLevel() int {
	switch c.Words {
	case "advanced":
		return 2
	case "rare":
		return 3
	}
	return 0
}

// ModelFor is the model to ask the engine for.
func (c Config) ModelFor(name string) string {
	if c.Model != "" && name == c.Engine {
		return c.Model
	}
	i, _ := engine.Lookup(name)
	return i.Default
}

// Kind of value a setting holds.
type Kind int

// Kinds.
const (
	Choice Kind = iota
	Bool
	Int
	String
)

// Option is one value of a choice setting.
type Option struct{ Value, Label, Note string }

// Setting describes one setting.
type Setting struct {
	Key      string
	Group    string
	Label    string
	Help     string
	Kind     Kind
	Min, Max int
	Options  func(c Config) []Option // choices; for String settings, suggestions
	get      func(c *Config) any
}

// Get returns the value as text.
func (s Setting) Get(c Config) string {
	switch v := s.get(&c).(type) {
	case *string:
		return *v
	case *bool:
		if *v {
			return "on"
		}
		return "off"
	case *int:
		return strconv.Itoa(*v)
	}
	return ""
}

// Show returns the value as the settings screen prints it.
func (s Setting) Show(c Config) string {
	v := s.Get(c)
	if s.Kind == Choice {
		for _, o := range s.Options(c) {
			if o.Value == v {
				return o.Label
			}
		}
	}
	switch {
	case s.Key == "stop_at":
		return v + "%"
	case v != "":
		return v
	case s.Key == "model":
		if m := c.ModelFor(c.Engine); m != "" {
			return m
		}
		return "engine default"
	case s.Key == "library":
		return "~/Glossa"
	}
	return "not set"
}

// Set parses and stores a value.
func (s Setting) Set(c *Config, v string) error {
	switch p := s.get(c).(type) {
	case *bool:
		switch strings.ToLower(v) {
		case "on", "true", "yes", "1":
			*p = true
		case "off", "false", "no", "0":
			*p = false
		default:
			return fmt.Errorf("%s takes on or off", s.Key)
		}
	case *int:
		n, err := strconv.Atoi(v)
		if err != nil || n < s.Min || n > s.Max {
			return fmt.Errorf("%s takes a number from %d to %d", s.Key, s.Min, s.Max)
		}
		*p = n
	case *string:
		if s.Kind == Choice {
			var values []string
			for _, o := range s.Options(*c) {
				values = append(values, o.Value)
			}
			if !slices.Contains(values, v) && !(s.Key == "language" && len(v) >= 2 && len(v) <= 8) {
				return fmt.Errorf("%s takes one of: %s", s.Key, strings.Join(values, ", "))
			}
		}
		*p = v
	}
	return nil
}

func fixed(o ...Option) func(Config) []Option { return func(Config) []Option { return o } }

// Settings in the order they are shown.
var Settings = []Setting{
	{Key: "language", Group: "Reading", Label: "Your language", Help: "Recaps and translations are written in it.",
		Options: func(Config) []Option {
			var out []Option
			for _, l := range prompt.Languages {
				out = append(out, Option{l.Code, l.Name, l.Native})
			}
			return out
		}, get: func(c *Config) any { return &c.Language }},
	{Key: "meanings", Group: "Reading", Label: "Meanings in", Help: "The language of word and sentence popups. Needs no new AI calls.",
		Options: fixed(Option{"both", "English and yours", ""}, Option{"english", "English only", "stay in English"},
			Option{"translation", "Yours only", ""}),
		get: func(c *Config) any { return &c.Meanings }},
	{Key: "words", Group: "Reading", Label: "Words marked", Help: "Which words get an underline. Changing it needs no new AI calls.",
		Options: fixed(Option{"all", "Anything hard", "upper intermediate and up"},
			Option{"advanced", "Advanced only", "what an advanced reader would stop at"},
			Option{"rare", "Rare only", "archaic and rare words"}, Option{"off", "None", "no word popups"}),
		get: func(c *Config) any { return &c.Words }},
	{Key: "underline", Group: "Reading", Label: "Underlines", Help: "How words and names that can be tapped are shown.",
		Options: fixed(Option{"dotted", "Normal", ""}, Option{"faint", "Faint", "barely there"},
			Option{"none", "Hidden", "a clean page, words and names still open on tap"}),
		get: func(c *Config) any { return &c.Underline }},
	{Key: "sentences", Group: "Reading", Label: "Plain sentences", Help: "Paraphrase sentences whose structure is hard.",
		Kind: Bool, get: func(c *Config) any { return &c.Sentences }},
	{Key: "recaps", Group: "Reading", Label: "Recaps", Help: "Where the short summary of a section goes.",
		Options: fixed(Option{"after", "After each section", ""}, Option{"before", "Before the next section", "shown as \"Previously\""},
			Option{"tap", "When tapped", "a link at the end of a section opens it"},
			Option{"off", "None", "no recap is written, which costs less"}),
		get: func(c *Config) any { return &c.Recaps }},
	{Key: "names", Group: "Reading", Label: "Name reminders", Help: "Tap a name to see who it is, with no spoilers.",
		Kind: Bool, get: func(c *Config) any { return &c.Names }},
	{Key: "word_list", Group: "Reading", Label: "Word list", Help: "A list of the marked words to review.",
		Options: fixed(Option{"off", "None", ""}, Option{"section", "After each section", ""}, Option{"end", "At the end of the book", ""}),
		get:     func(c *Config) any { return &c.WordList }},
	{Key: "repeats", Group: "Reading", Label: "Repeated words", Help: "How often the same word is underlined.",
		Options: fixed(Option{"all", "Every time", ""}, Option{"first", "First time in a section", "quieter page"}),
		get:     func(c *Config) any { return &c.Repeats }},
	{Key: "ipa", Group: "Reading", Label: "Pronunciation", Help: "Show IPA in word popups. Applies to sections processed from now on.",
		Kind: Bool, get: func(c *Config) any { return &c.IPA }},

	{Key: "engine", Group: "AI", Label: "Engine", Help: "The AI tool you are signed in to.",
		Options: func(Config) []Option {
			var out []Option
			for _, e := range engine.All {
				note := e.Note
				if e.Program != "" && !engine.Installed(e.Name) {
					note = "not installed"
				}
				out = append(out, Option{e.Name, e.Title, note})
			}
			return out
		}, get: func(c *Config) any { return &c.Engine }},
	{Key: "model", Group: "AI", Label: "Model", Help: "Empty uses the engine's default.", Kind: String,
		Options: func(c Config) []Option {
			info, _ := engine.Lookup(c.Engine)
			out := []Option{{"", "Default", info.Default}}
			for _, m := range info.Models {
				out = append(out, Option{m, m, ""})
			}
			return out
		}, get: func(c *Config) any { return &c.Model }},
	{Key: "effort", Group: "AI", Label: "Effort", Help: "How long the model thinks. Claude Code only.",
		Options: fixed(Option{"", "Default", ""}, Option{"low", "Low", "faster, marks fewer words"},
			Option{"medium", "Medium", ""}, Option{"high", "High", "slower"}),
		get: func(c *Config) any { return &c.Effort }},
	{Key: "command", Group: "AI", Label: "Own command", Help: "Used by the engine \"Your own command\".", Kind: String,
		get: func(c *Config) any { return &c.Command }},

	{Key: "parallel", Group: "Running", Label: "Sections at once", Help: "Higher is faster. 1 gives each section the full story before it.",
		Kind: Int, Min: 1, Max: 8, get: func(c *Config) any { return &c.Parallel }},
	{Key: "stop_at", Group: "Running", Label: "Stop at usage", Help: "Percent of your 5 hour limit at which a run pauses. 100 never pauses early.",
		Kind: Int, Min: 10, Max: 100, get: func(c *Config) any { return &c.StopAt }},
	{Key: "retries", Group: "Running", Label: "Retries", Help: "Extra tries when a reply cannot be used.",
		Kind: Int, Min: 0, Max: 5, get: func(c *Config) any { return &c.Retries }},
	{Key: "timeout", Group: "Running", Label: "Timeout in seconds", Help: "Give up on one section after this long.",
		Kind: Int, Min: 60, Max: 3600, get: func(c *Config) any { return &c.Timeout }},
	{Key: "update_check", Group: "Running", Label: "Check for new versions", Kind: Bool,
		Help: "Asks github.com once a day which version is newest. Nothing about you or your books is sent.",
		get:  func(c *Config) any { return &c.UpdateCheck }},

	{Key: "layout", Group: "Books", Label: "Book layout", Help: "Keep the original file with its cover, pictures and style, or build a plain one from the text.",
		Options: fixed(Option{"original", "Original", "cover, pictures and metadata stay"}, Option{"clean", "Clean", "text only, one quiet style"}),
		get:     func(c *Config) any { return &c.Layout }},
	{Key: "section_size", Group: "Books", Label: "Section size", Help: "Preferred words per section when a book is added.",
		Kind: Int, Min: 800, Max: 8000, get: func(c *Config) any { return &c.SectionSize }},
	{Key: "open_after_build", Group: "Books", Label: "Open after building", Help: "Open the EPUB in your reading app.",
		Kind: Bool, get: func(c *Config) any { return &c.OpenAfter }},
	{Key: "library", Group: "Books", Label: "Library folder", Help: "Where books are kept. Empty means ~/Glossa.", Kind: String,
		get: func(c *Config) any { return &c.Library }},
}

// Find a setting by key.
func Find(key string) (Setting, bool) {
	for _, s := range Settings {
		if s.Key == key {
			return s, true
		}
	}
	return Setting{}, false
}
