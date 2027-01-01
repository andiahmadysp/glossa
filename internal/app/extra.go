package app

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/andiahmadysp/glossa/internal/book"
	"github.com/andiahmadysp/glossa/internal/config"
	"github.com/andiahmadysp/glossa/internal/engine"
	"github.com/andiahmadysp/glossa/internal/epub"
	"github.com/andiahmadysp/glossa/internal/glossary"
	"github.com/andiahmadysp/glossa/internal/text"
)

//go:embed skill.md
var skill []byte

// SkillPath is where the Claude Code skill is installed.
func SkillPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".claude", "skills", "glossa", "SKILL.md")
}

// InstallSkill writes the Claude Code skill. A different skill already there is kept beside it,
// and its path returned.
func InstallSkill() (path, backup string, err error) {
	path = SkillPath()
	if old, err := os.ReadFile(path); err == nil && !bytes.Equal(old, skill) {
		backup = path + ".bak"
		if err := text.AtomicWrite(backup, old); err != nil {
			return path, "", err
		}
	}
	return path, backup, text.AtomicWrite(path, skill)
}

// Check is one line of `glossa doctor`.
type Check struct {
	Name, Detail string
	OK, Required bool
}

// Doctor looks at the environment.
func (a App) Doctor() []Check {
	var out []Check
	found := false
	for _, e := range engine.All {
		if e.Program == "" {
			continue
		}
		c := Check{Name: e.Name, Detail: "not installed, see " + e.Install}
		if engine.Installed(e.Name) {
			found = true
			c.OK, c.Detail = true, "installed"
			if !e.Verified {
				c.Detail = "installed, not yet tested with glossa"
			}
		}
		out = append(out, c)
	}
	name := a.EngineName("", book.Meta{})
	chosen, _ := engine.Lookup(name)
	ready := name == "custom" && a.engineCommand() != "" || name == "demo" || engine.Installed(name)
	detail := chosen.Title
	if name == "demo" {
		detail = "demo, made up answers"
	}
	if name != a.Config.Engine {
		detail += " (from GLOSSA_ENGINE)"
	}
	if !ready {
		detail = name + " is selected but not available"
		if !found {
			detail = "no AI tool found. Install one and sign in"
		}
	}
	out = append(out, Check{Name: "selected", Detail: detail, OK: ready, Required: true})

	home := a.Config.LibraryDir()
	lib := Check{Name: "library", Detail: home, OK: true, Required: true}
	if err := writable(home); err != nil {
		lib.OK, lib.Detail = false, err.Error()
	}
	out = append(out, lib, Check{Name: "settings", Detail: config.Path(), OK: true})
	for _, tool := range []struct{ name, missing string }{{"epubcheck", "not installed (optional, checks built files)"}} {
		_, err := exec.LookPath(tool.name)
		c := Check{Name: tool.name, OK: err == nil, Detail: "installed"}
		if err != nil {
			c.Detail = tool.missing
		}
		out = append(out, c)
	}
	_, err := os.Stat(SkillPath())
	c := Check{Name: "skill", OK: err == nil, Detail: "installed"}
	if err != nil {
		c.Detail = "not installed (optional: glossa install-skill)"
	}
	return append(out, c)
}

// writable checks that files can be created in dir, or in its closest existing parent.
func writable(dir string) error {
	for {
		info, err := os.Stat(dir)
		if err == nil {
			if !info.IsDir() {
				return fmt.Errorf("%s is not a folder", dir)
			}
			f, err := os.CreateTemp(dir, ".glossa-*")
			if err != nil {
				return err
			}
			f.Close()
			return os.Remove(f.Name())
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return err
		}
		dir = parent
	}
}

// TestEngine makes one very small call to see that the engine is signed in.
func (a App) TestEngine(ctx context.Context) (engine.Result, error) {
	name := a.EngineName("", book.Meta{})
	e, err := engine.New(name, a.engineCommand())
	if err != nil {
		return engine.Result{}, err
	}
	res, err := e.Run(ctx, engine.Request{
		Prompt: `Reply with exactly this JSON object and nothing else: {"ok":true}`,
		System: "You reply with one JSON object and nothing else.",
		Schema: `{"type":"object","properties":{"ok":{"type":"boolean"}},"required":["ok"]}`,
		Model:  a.Config.ModelFor(name), Effort: "low", Timeout: 2 * time.Minute,
	}, nil)
	if err == nil && !strings.Contains(res.Text, "ok") {
		err = fmt.Errorf("unexpected reply: %s", text.Prefix(res.Text, 120))
	}
	return res, err
}

// Anki writes the marked words of a book as a tab separated file Anki imports, and returns
// the number of cards.
func (a App) Anki(b *book.Book, out string) (string, int, error) {
	sum, err := b.Summary()
	if err != nil {
		return "", 0, err
	}
	g, err := b.Glossary()
	if err != nil {
		return "", 0, err
	}
	o := a.BuildOptions()
	o.NoWords = false // cards are wanted even when the page has no underlines
	words := epub.Marked(g.Words, o)
	forms := map[string]string{}
	for _, w := range words {
		for _, f := range w.Forms {
			forms[text.Lower(f)] = w.Key
		}
	}
	matcher := glossary.NewMatcher(forms)
	example := map[string]string{}
	for _, s := range sum.Sections {
		for _, block := range s.Blocks {
			if block[0] != "p" {
				continue
			}
			runes := []rune(strings.ReplaceAll(block[1], "\n", " "))
			for _, m := range matcher.Find(runes) {
				if example[m.Key] == "" {
					example[m.Key] = sentenceAround(runes, m.Start, m.End)
				}
			}
		}
	}
	clean := func(s string) string {
		return strings.NewReplacer("\t", " ", "\n", " ", "&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
	}
	var sb strings.Builder
	sb.WriteString("#separator:tab\n#html:true\n#deck:glossa::" + strings.NewReplacer("\n", " ", ":", " ").Replace(sum.Meta.Title) + "\n#columns:Front\tBack\n")
	slices.SortFunc(words, func(x, y book.Word) int { return strings.Compare(strings.ToLower(x.Key), strings.ToLower(y.Key)) })
	count := 0
	for _, w := range words {
		ex, ok := example[w.Key]
		if !ok {
			continue
		}
		front := "<b>" + clean(w.Key) + "</b><br><small>" + ex + "</small>"
		back := "<i>" + clean(w.Pos) + "</i> " + clean(w.En)
		if w.Tr != "" && sum.Meta.Lang != "en" {
			back += "<br>" + clean(w.Tr)
		}
		if w.IPA != "" {
			back += "<br>/" + clean(strings.Trim(w.IPA, "/[] ")) + "/"
		}
		sb.WriteString(front + "\t" + back + "\n")
		count++
	}
	if count == 0 {
		return "", 0, errors.New("no words to export yet. Process the book first, or mark more of them with: glossa config set words all")
	}
	if out == "" {
		out = filepath.Join(b.OutDir(), strings.TrimSuffix(epub.FileName(sum.Meta.Title), ".epub")+" anki.txt")
	}
	out = config.Expand(out)
	return out, count, text.AtomicWrite(out, []byte(sb.String()))
}

// sentenceAround returns the sentence that holds runes [start, end), with that part in bold.
func sentenceAround(r []rune, start, end int) string {
	stop := func(i int) bool {
		return strings.ContainsRune(".!?", r[i]) && (i+1 >= len(r) || r[i+1] == ' ' || strings.ContainsRune(`”"’'`, r[i+1]))
	}
	from := 0
	for i := start - 1; i >= 0; i-- {
		if stop(i) {
			from = i + 1
			break
		}
	}
	to := len(r)
	for i := end; i < len(r); i++ {
		if stop(i) {
			to = i + 1
			break
		}
	}
	from, to = max(from, start-140), min(to, end+140)
	esc := strings.NewReplacer("\t", " ", "&", "&amp;", "<", "&lt;", ">", "&gt;").Replace
	return esc(strings.TrimLeft(string(r[from:start]), ` ”"’`)) + "<b>" + esc(string(r[start:end])) + "</b>" + esc(string(r[end:to]))
}
