//go:build !windows

package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// fake puts a shell script named program first on PATH.
func fake(t *testing.T, program, script string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, program), []byte("#!/bin/sh\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	older.Store(false)
}

func events(lines ...string) string {
	return "cat >/dev/null\ncat <<'END'\n" + strings.Join(lines, "\n") + "\nEND\n"
}

const (
	initLine  = `{"type":"system","subtype":"init","model":"claude-test"}`
	thinkLine = `{"type":"system","subtype":"thinking_tokens","estimated_tokens":120}`
	recapLine = `{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"input_json_delta","partial_json":"{\"recap\":\"x\","}}}`
	wordsLine = `{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"input_json_delta","partial_json":"\"words\":[{\"key\":\"a\"}]}"}}}`
	limitLine = `{"type":"rate_limit_event","rate_limit_info":{"status":"allowed","resetsAt":2000000000,"unifiedWindows":{"five_hour":{"utilization":0.5,"resetsAt":2000000000},"seven_day":{"utilization":0.25,"resetsAt":2000100000}}}}`
	okLine    = `{"type":"result","is_error":false,"result":"","structured_output":{"recap":"x"},"total_cost_usd":0.01,"usage":{"input_tokens":10,"cache_read_input_tokens":5,"cache_creation_input_tokens":1,"output_tokens":7}}`
)

func TestClaudeStream(t *testing.T) {
	fake(t, "claude", events(initLine, limitLine, thinkLine, recapLine, wordsLine, "not json", okLine))
	var seen []Progress
	res, err := claude{}.Run(context.Background(), Request{Prompt: "p"}, func(p Progress) { seen = append(seen, p) })
	if err != nil {
		t.Fatal(err)
	}
	if res.Text != `{"recap":"x"}` || res.TokensIn != 16 || res.TokensOut != 7 || res.Model != "claude-test" {
		t.Fatalf("%+v", res)
	}
	var phases []string
	var limit *Limit
	for _, p := range seen {
		if p.Limit != nil {
			limit = p.Limit
			continue
		}
		s := p.Phase + " " + p.Part
		if len(phases) == 0 || phases[len(phases)-1] != s {
			phases = append(phases, s)
		}
	}
	want := []string{"starting ", "thinking ", "writing recap", "writing words"}
	if !reflect.DeepEqual(phases, want) {
		t.Fatalf("phases %q", phases)
	}
	if limit == nil || limit.FiveHour != 0.5 || limit.Week != 0.25 || limit.FiveHourReset.Unix() != 2000000000 {
		t.Fatalf("limit %+v", limit)
	}
}

func TestClaudeArguments(t *testing.T) {
	args := claudeArgs(Request{Schema: "{}", System: "s", Effort: "low"}, false)
	joined := strings.Join(args, " ")
	for _, want := range []string{"--model sonnet", "--json-schema {}", "--effort low", "--system-prompt s", "--strict-mcp-config", "stream-json", "--no-session-persistence"} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in %q", want, joined)
		}
	}
	if i := slices.Index(args, "--tools"); i < 0 || args[i+1] != "" {
		t.Error("tools must be off")
	}
	if basic := strings.Join(claudeArgs(Request{Schema: "{}", Model: "opus"}, true), " "); strings.Contains(basic, "--json-schema") || !strings.Contains(basic, "--model opus") {
		t.Errorf("basic arguments: %q", basic)
	}
}

func TestClaudeOlderVersion(t *testing.T) {
	fake(t, "claude", `case "$*" in *--json-schema*) echo "error: unknown option '--json-schema'" >&2; exit 1;; esac
`+events(`{"type":"result","is_error":false,"result":"{\"ok\":1}","usage":{}}`))
	res, err := claude{}.Run(context.Background(), Request{Prompt: "p", Schema: "{}"}, nil)
	if err != nil || res.Text != `{"ok":1}` {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestClaudeFailures(t *testing.T) {
	fake(t, "claude", events(`{"type":"result","is_error":true,"result":"You've hit your usage limit","api_error_status":429}`)+"exit 1\n")
	_, err := claude{}.Run(context.Background(), Request{Prompt: "p"}, nil)
	var limit *LimitError
	if !errors.As(err, &limit) {
		t.Fatalf("want a limit error, got %T %v", err, err)
	}
	fake(t, "claude", events(`{"type":"result","is_error":true,"result":"Not logged in. Please run /login"}`)+"exit 1\n")
	_, err = claude{}.Run(context.Background(), Request{Prompt: "p"}, nil)
	var setup *SetupError
	if !errors.As(err, &setup) {
		t.Fatalf("want a setup error, got %T %v", err, err)
	}
}

func TestErrorPutsWarningsLast(t *testing.T) {
	fake(t, "copilot", "cat >/dev/null\necho 'Warning: x' >&2\necho 'boom'\nexit 1\n")
	e, err := New("copilot", "")
	if err != nil {
		t.Fatal(err)
	}
	_, err = e.Run(context.Background(), Request{Prompt: "p"}, nil)
	if err == nil || err.Error() != "exit 1: boom | Warning: x" {
		t.Fatalf("%v", err)
	}
}

func TestCustomEngineAndEmptyFolder(t *testing.T) {
	e, err := New("custom", `sh -c 'ls; cat; printf "%s" "$1"' name "two words"`)
	if err != nil {
		t.Fatal(err)
	}
	res, err := e.Run(context.Background(), Request{Prompt: "from stdin "}, nil)
	if err != nil || res.Text != "from stdin two words" {
		t.Fatalf("%q %v", res.Text, err)
	}
	if _, err := New("custom", ""); err == nil {
		t.Fatal("custom needs a command")
	}
	if _, err := New("nope", ""); err == nil {
		t.Fatal("unknown engine accepted")
	}
}

func TestTimeoutAndCancelStopChildren(t *testing.T) {
	e, _ := New("custom", "sh -c 'sleep 30 & sleep 30'")
	start := time.Now()
	_, err := e.Run(context.Background(), Request{Timeout: 300 * time.Millisecond}, nil)
	if err == nil || !strings.Contains(err.Error(), "no reply after") {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(200*time.Millisecond, cancel)
	if _, err := e.Run(ctx, Request{}, nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if time.Since(start) > 5*time.Second {
		t.Fatal("children kept running")
	}
}

func TestPlainCommands(t *testing.T) {
	argv, stdin := command2("antigravity", Request{Prompt: "P", Model: "m", Timeout: time.Minute})
	if stdin != "" || argv[len(argv)-1] != "P" || !slices.Contains(argv, "60s") {
		t.Fatalf("%q %q", argv, stdin)
	}
	argv, stdin = command2("codex", Request{Prompt: "P", Model: "m"})
	if stdin != "P" || argv[len(argv)-1] != "-" || !slices.Contains(argv, "-m") {
		t.Fatalf("%q %q", argv, stdin)
	}
	if _, err := (stdio{name: "ollama"}).Run(context.Background(), Request{}, nil); err == nil {
		t.Fatal("ollama needs a model")
	}
}
