package engine

import (
	"context"
	"encoding/json"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

var demoTarget = regexp.MustCompile(`about (\d+) words`)

// Demo makes a reply up from the section text, offline and free. It is used by tests, by
// screenshots and to try the screens without an AI tool.
type Demo struct{}

// Name of the engine.
func (Demo) Name() string { return "demo" }

// Run picks long words from the section and writes placeholder notes about them.
func (Demo) Run(ctx context.Context, r Request, progress func(Progress)) (Result, error) {
	delay := 40 * time.Millisecond
	if os.Getenv("GLOSSA_DEMO_FAST") != "" {
		delay = 0
	}
	section := r.Prompt
	if i := strings.LastIndex(section, "# This section:"); i >= 0 {
		section = section[i:]
		if j := strings.Index(section, "\n\n"); j >= 0 {
			section = section[j:]
		}
		section, _, _ = strings.Cut(section, "# Your task")
	}
	var words []map[string]any
	seen := map[string]bool{}
	for _, f := range strings.FieldsFunc(section, func(c rune) bool { return !unicode.IsLetter(c) }) {
		w := strings.ToLower(f)
		if len(w) >= 10 && !seen[w] && len(words) < 12 {
			seen[w] = true
			words = append(words, map[string]any{"key": w, "forms": []string{w}, "pos": "n.", "en": "a demo definition", "tr": "contoh arti", "level": 2})
		}
	}
	names := []map[string]string{}
	for _, f := range strings.Fields(section) {
		n := strings.TrimFunc(f, func(c rune) bool { return !unicode.IsLetter(c) })
		if len(n) > 4 && unicode.IsUpper([]rune(n)[0]) && !slices.ContainsFunc(names, func(m map[string]string) bool { return m["name"] == n }) && len(names) < 3 {
			names = append(names, map[string]string{"name": n, "note": "A demo note."})
		}
	}
	const line = "Ini ringkasan contoh dari mesin demo tanpa model. "
	target := 100
	if m := demoTarget.FindStringSubmatch(r.Prompt); m != nil {
		target, _ = strconv.Atoi(m[1])
	}
	recap := strings.TrimSpace(strings.Repeat(line, max(5, target/len(strings.Fields(line)))))
	reply, _ := json.Marshal(map[string]any{"recap": recap, "gist": "Demo gist.", "words": words, "sentences": []any{}, "names": names})
	w := newWatcher(progress)
	w.emit(Progress{Phase: Starting, Model: "demo"})
	for i := 1; i <= 8; i++ {
		select {
		case <-ctx.Done():
			return Result{}, ctx.Err()
		case <-time.After(delay * 4):
		}
		w.last.Thinking = i * 90
		w.emit(Progress{Phase: Thinking, Thinking: i * 90})
	}
	step := max(1, len(reply)/30)
	for i := 0; i < len(reply); i += step {
		select {
		case <-ctx.Done():
			return Result{}, ctx.Err()
		case <-time.After(delay * 3):
		}
		w.write(string(reply[i:min(i+step, len(reply))]))
	}
	return Result{Text: string(reply), Model: "demo", TokensIn: len(r.Prompt) / 4, TokensOut: len(reply) / 4}, nil
}
