// Package engine talks to the AI command line tools you already sign in to yourself.
// glossa never handles keys. The contract is small: prompt in, a reply with one JSON object out.
package engine

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/andiahmadysp/glossa/internal/text"
)

// Request is one call.
type Request struct {
	Prompt  string
	Schema  string // JSON Schema, for engines that can enforce it
	System  string
	Model   string // empty picks the engine default
	Effort  string // empty picks the engine default
	Timeout time.Duration
}

// Phases of a call.
const (
	Starting = "starting"
	Thinking = "thinking"
	Writing  = "writing"
)

// Progress is what an engine can tell while it works.
type Progress struct {
	Phase    string // Starting, Thinking or Writing
	Part     string // which field is being written: recap, words, sentences, names
	Words    int    // glossary words written so far
	Thinking int    // thinking tokens so far
	Model    string // resolved model name, when reported
	Limit    *Limit // subscription usage, when reported
}

// Limit is the state of a subscription's usage windows, as fractions of 1.
type Limit struct {
	FiveHour, Week           float64
	FiveHourReset, WeekReset time.Time
}

// Result of a call.
type Result struct {
	Text      string
	TokensIn  int
	TokensOut int
	Cost      float64 // estimate in US dollars at API prices, 0 when unknown
	Model     string
}

// LimitError means the subscription or quota ran out. Retrying now will not help.
type LimitError struct {
	Message string
	Reset   time.Time
}

func (e *LimitError) Error() string { return e.Message }

// SetupError means the engine cannot work until the user fixes something.
type SetupError struct{ Message string }

func (e *SetupError) Error() string { return e.Message }

// Engine is one AI command line tool.
type Engine interface {
	Name() string
	// Run sends the request. progress may be nil and is called from Run's goroutine.
	Run(ctx context.Context, r Request, progress func(Progress)) (Result, error)
}

// Info describes an engine for the setup screen and `glossa doctor`.
type Info struct {
	Name     string
	Program  string // executable looked up on PATH
	Title    string
	Note     string
	Default  string   // default model, empty means the tool's own default
	Models   []string // suggestions; any model name can be typed
	Effort   bool     // supports an effort level
	Verified bool     // tested on a real machine
	Install  string
}

// All engines, in the order they are offered.
var All = []Info{
	{Name: "claude", Program: "claude", Title: "Claude Code", Note: "Uses your Claude plan. Shows live progress.",
		Default: "sonnet", Models: []string{"sonnet", "opus", "haiku"}, Effort: true, Verified: true,
		Install: "https://claude.com/claude-code"},
	{Name: "antigravity", Program: "agy", Title: "Antigravity CLI", Note: "Uses your Google plan.",
		Default: "gemini-4-hydrogen-high", Models: []string{"gemini-4-hydrogen-high", "gemini-4-hydrogen-medium"}, Verified: true,
		Install: "https://antigravity.google"},
	{Name: "copilot", Program: "copilot", Title: "GitHub Copilot CLI", Note: "Uses your Copilot plan.", Verified: true,
		Install: "https://github.com/github/copilot-cli"},
	{Name: "codex", Program: "codex", Title: "Codex CLI", Note: "Uses your ChatGPT plan.",
		Install: "https://github.com/openai/codex"},
	{Name: "gemini", Program: "gemini", Title: "Gemini CLI", Note: "Needs an API key or a business sign in.",
		Install: "https://github.com/google-gemini/gemini-cli"},
	{Name: "ollama", Program: "ollama", Title: "Ollama", Note: "Runs on this computer. Nothing leaves it. Pick a model.", Verified: true,
		Install: "https://ollama.com"},
	{Name: "custom", Title: "Your own command", Note: "Reads the prompt on stdin, prints the reply."},
}

// Lookup returns the description of an engine.
func Lookup(name string) (Info, bool) {
	for _, i := range All {
		if i.Name == name {
			return i, true
		}
	}
	return Info{}, false
}

// Names of all engines.
func Names() []string {
	out := make([]string, len(All))
	for i, e := range All {
		out[i] = e.Name
	}
	return out
}

// Installed reports whether the engine's program is on PATH.
func Installed(name string) bool {
	i, ok := Lookup(name)
	if !ok || i.Program == "" {
		return false
	}
	_, err := exec.LookPath(i.Program)
	return err == nil
}

// New returns an engine. command is used by the custom engine only.
func New(name, command string) (Engine, error) {
	switch name {
	case "claude":
		return claude{}, nil
	case "demo": // offline stand in for screenshots and tests
		return Demo{}, nil
	case "custom":
		argv, err := splitCommand(command)
		if err != nil || len(argv) == 0 {
			return nil, &SetupError{"the custom engine needs a command. Set it with: glossa config set command \"your-tool --flag\""}
		}
		return stdio{name: "custom", argv: func(r Request) ([]string, string) { return argv, r.Prompt }}, nil
	}
	info, ok := Lookup(name)
	if !ok {
		return nil, &SetupError{fmt.Sprintf("unknown engine %q. Choose: %s", name, strings.Join(Names(), ", "))}
	}
	return stdio{name: info.Name, argv: func(r Request) ([]string, string) { return command2(info.Name, r) }}, nil
}

// command2 builds the argument list of a plain engine and says what goes on stdin.
func command2(name string, r Request) ([]string, string) {
	with := func(argv []string, flag string) []string {
		if r.Model != "" {
			argv = append(argv, flag, r.Model)
		}
		return argv
	}
	prompt := r.Prompt
	switch name {
	case "copilot":
		return with([]string{"copilot", "-s", "--no-custom-instructions", "--disable-builtin-mcps", "--no-ask-user",
			"--no-color", "--no-auto-update", "--available-tools="}, "--model"), prompt
	case "gemini":
		return with([]string{"gemini", "-p", "", "-o", "text", "--approval-mode", "plan", "--skip-trust", "-e", "none"}, "-m"), prompt
	case "codex":
		argv := with([]string{"codex", "exec", "--skip-git-repo-check", "--sandbox", "read-only"}, "-m")
		return append(argv, "-"), prompt
	case "ollama":
		return []string{"ollama", "run", r.Model}, prompt
	case "antigravity": // takes the prompt as an argument, not on stdin
		argv := with([]string{"agy", "--sandbox", "--disable-slash-commands"}, "--model")
		return append(argv, "--print-timeout", fmt.Sprintf("%ds", int(r.Timeout.Seconds())), "-p", prompt), ""
	}
	return []string{name}, prompt
}

// splitCommand splits a command line with shell style quoting. No expansion happens.
func splitCommand(s string) ([]string, error) {
	var out []string
	var cur strings.Builder
	var quote rune
	started, escaped := false, false
	for _, r := range s {
		switch {
		case escaped:
			cur.WriteRune(r)
			escaped = false
		case r == '\\' && quote != '\'' && os.PathSeparator != '\\':
			escaped, started = true, true
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '\'' || r == '"':
			quote, started = r, true
		case r == ' ' || r == '\t' || r == '\n':
			if started {
				out = append(out, cur.String())
				cur.Reset()
				started = false
			}
		default:
			cur.WriteRune(r)
			started = true
		}
	}
	if quote != 0 || escaped {
		return nil, errors.New("unclosed quote in command")
	}
	if started {
		out = append(out, cur.String())
	}
	return out, nil
}

var limitHints = []string{"usage limit", "rate limit", "limit reached", "too many requests", "429", "quota",
	"premium request", "overloaded", "hour limit", "hit your", "weekly limit"}

var setupHints = []string{"not logged in", "please run /login", "please log in", "authentication", "unauthorized",
	"invalid api key", "model not found", "unknown model", "no such model", "there's an issue with the selected model"}

// classify turns a failure message into a LimitError or SetupError when it reads like one.
func classify(msg string) error {
	low := strings.ToLower(msg)
	has := func(list []string) bool {
		return slices.ContainsFunc(list, func(h string) bool { return strings.Contains(low, h) })
	}
	switch {
	case has(limitHints):
		return &LimitError{Message: msg}
	case has(setupHints):
		return &SetupError{msg}
	}
	return errors.New(msg)
}

// tail keeps the last n bytes of what is written to it.
type tail struct {
	n    int
	data []byte
}

func (t *tail) Write(p []byte) (int, error) {
	t.data = append(t.data, p...)
	if len(t.data) > t.n {
		t.data = t.data[len(t.data)-t.n:]
	}
	return len(p), nil
}

// process runs argv in an empty folder, so no project files or instructions leak into the reply,
// and hands each chunk of stdout to read.
func process(ctx context.Context, argv []string, stdin string, timeout time.Duration, read func(io.Reader) error) (string, error) {
	if _, err := exec.LookPath(argv[0]); err != nil {
		return "", &SetupError{fmt.Sprintf("%q was not found. Install it and sign in, or choose another engine (glossa doctor)", argv[0])}
	}
	dir, err := os.MkdirTemp("", "glossa-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	if timeout <= 0 {
		timeout = 10 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader(stdin)
	isolate(cmd)
	cmd.WaitDelay = 3 * time.Second
	stderr := &tail{n: 2000}
	cmd.Stderr = stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	if err := cmd.Start(); err != nil {
		return "", err
	}
	readErr := read(out)
	_, _ = io.Copy(io.Discard, out)
	waitErr := cmd.Wait()
	note := strings.TrimSpace(string(stderr.data))
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return note, fmt.Errorf("no reply after %s", timeout)
	case ctx.Err() != nil:
		return note, ctx.Err()
	case waitErr != nil:
		return note, waitErr
	}
	return note, readErr
}

// failure builds an error message from stdout and stderr, warnings last.
func failure(err error, stdout, stderr string) error {
	var exit *exec.ExitError
	var setup *SetupError
	if errors.Is(err, context.Canceled) || errors.As(err, &setup) {
		return err
	}
	clip := func(s string) string {
		if len(s) > 600 {
			s = s[len(s)-600:]
		}
		return strings.ToValidUTF8(s, "")
	}
	lines := strings.Split(strings.TrimSpace(clip(stdout)+"\n"+clip(stderr)), "\n")
	slices.SortStableFunc(lines, func(a, b string) int {
		rank := func(s string) int {
			if strings.HasPrefix(s, "Warning:") {
				return 1
			}
			return 0
		}
		return rank(a) - rank(b)
	})
	var kept []string
	for _, l := range lines {
		if strings.TrimSpace(l) != "" {
			kept = append(kept, strings.TrimSpace(l))
		}
	}
	head := "the engine returned nothing"
	if errors.As(err, &exit) {
		head = fmt.Sprintf("exit %d", exit.ExitCode())
	} else if err != nil {
		head = err.Error()
	}
	if len(kept) > 0 {
		head += ": " + strings.Join(kept, " | ")
	}
	return classify(text.Clean(head))
}

// stdio is an engine that prints its reply on stdout.
type stdio struct {
	name string
	argv func(Request) ([]string, string)
}

func (s stdio) Name() string { return s.name }

func (s stdio) Run(ctx context.Context, r Request, progress func(Progress)) (Result, error) {
	if s.name == "ollama" && r.Model == "" {
		return Result{}, &SetupError{"ollama needs a model. Set one with: glossa config set model <name> (see: ollama list)"}
	}
	argv, stdin := s.argv(r)
	var out strings.Builder
	w := newWatcher(progress)
	w.emit(Progress{Phase: Starting, Model: r.Model})
	note, err := process(ctx, argv, stdin, r.Timeout, func(rd io.Reader) error {
		br := bufio.NewReader(rd)
		buf := make([]byte, 4096)
		for {
			n, err := br.Read(buf)
			if n > 0 {
				out.Write(buf[:n])
				w.write(string(buf[:n]))
			}
			if err == io.EOF {
				return nil
			}
			if err != nil {
				return err
			}
		}
	})
	reply := strings.TrimSpace(out.String())
	if err != nil || reply == "" {
		return Result{}, failure(err, reply, note)
	}
	return Result{Text: reply, Model: r.Model}, nil
}

// watcher follows a JSON reply as it is written, to say which part is being worked on.
type watcher struct {
	progress func(Progress)
	text     strings.Builder
	last     Progress
	sent     time.Time
}

func newWatcher(p func(Progress)) *watcher { return &watcher{progress: p} }

func (w *watcher) emit(p Progress) {
	if w.progress == nil {
		return
	}
	w.progress(p)
}

var parts = []string{"recap", "words", "sentences", "names"}

// write takes the next piece of the reply and reports at most a few times a second.
func (w *watcher) write(s string) {
	w.text.WriteString(s)
	all := w.text.String()
	p := Progress{Phase: Writing, Thinking: w.last.Thinking, Words: strings.Count(all, `"key"`)}
	at := -1
	for _, name := range parts {
		if i := strings.LastIndex(all, `"`+name+`"`); i > at {
			at, p.Part = i, name
		}
	}
	if p.Part != w.last.Part || p.Words != w.last.Words && time.Since(w.sent) > 120*time.Millisecond || w.last.Phase != Writing {
		w.last, w.sent = p, time.Now()
		w.emit(p)
	}
}
