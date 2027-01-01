package engine

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"strings"
	"sync/atomic"
	"time"
)

// claude runs Claude Code headless and follows its event stream.
type claude struct{}

func (claude) Name() string { return "claude" }

// older is set after an older Claude Code rejects the newer flags, so later calls skip them.
var older atomic.Bool

func claudeArgs(r Request, basic bool) []string {
	argv := []string{"claude", "-p", "--setting-sources", "project", "--tools", "", "--disable-slash-commands",
		"--no-session-persistence", "--output-format", "stream-json", "--verbose", "--include-partial-messages"}
	model := r.Model
	if model == "" {
		model = "sonnet"
	}
	argv = append(argv, "--model", model)
	if basic {
		return argv
	}
	// Our own short system prompt and no MCP servers keep the fixed cost per call small.
	argv = append(argv, "--strict-mcp-config")
	if r.System != "" {
		argv = append(argv, "--system-prompt", r.System)
	}
	if r.Schema != "" {
		argv = append(argv, "--json-schema", r.Schema)
	}
	if r.Effort != "" {
		argv = append(argv, "--effort", r.Effort)
	}
	return argv
}

type claudeEvent struct {
	Type    string `json:"type"`
	Subtype string `json:"subtype"`
	Model   string `json:"model"`

	EstimatedTokens int `json:"estimated_tokens"`

	Event struct {
		Type         string `json:"type"`
		ContentBlock struct {
			Type string `json:"type"`
		} `json:"content_block"`
		Delta struct {
			Type        string `json:"type"`
			Text        string `json:"text"`
			PartialJSON string `json:"partial_json"`
		} `json:"delta"`
	} `json:"event"`

	RateLimit *struct {
		Status   string `json:"status"`
		ResetsAt int64  `json:"resetsAt"`
		Windows  map[string]struct {
			Utilization float64 `json:"utilization"`
			ResetsAt    int64   `json:"resetsAt"`
			Status      string  `json:"status"`
		} `json:"unifiedWindows"`
	} `json:"rate_limit_info"`

	// result
	IsError    bool            `json:"is_error"`
	Result     string          `json:"result"`
	Structured json.RawMessage `json:"structured_output"`
	APIStatus  any             `json:"api_error_status"`
	Cost       float64         `json:"total_cost_usd"`
	Usage      struct {
		Input       int `json:"input_tokens"`
		CacheRead   int `json:"cache_read_input_tokens"`
		CacheCreate int `json:"cache_creation_input_tokens"`
		Output      int `json:"output_tokens"`
	} `json:"usage"`
}

type claudeRun struct {
	w      *watcher
	result *claudeEvent
	model  string
	limit  *Limit
	reset  time.Time
	denied bool
	other  tail // lines that were not events
}

func (c *claudeRun) handle(line []byte) {
	var e claudeEvent
	if json.Unmarshal(line, &e) != nil {
		c.other.Write(append(line, '\n'))
		return
	}
	switch e.Type {
	case "system":
		switch e.Subtype {
		case "init":
			c.model = e.Model
			c.w.emit(Progress{Phase: Starting, Model: e.Model})
		case "thinking_tokens":
			c.w.last.Phase, c.w.last.Thinking = Thinking, e.EstimatedTokens
			c.w.emit(Progress{Phase: Thinking, Thinking: e.EstimatedTokens})
		}
	case "stream_event":
		switch e.Event.Type {
		case "content_block_start":
			if e.Event.ContentBlock.Type == "thinking" {
				c.w.emit(Progress{Phase: Thinking, Thinking: c.w.last.Thinking})
			}
		case "content_block_delta":
			switch e.Event.Delta.Type {
			case "text_delta":
				c.w.write(e.Event.Delta.Text)
			case "input_json_delta":
				c.w.write(e.Event.Delta.PartialJSON)
			}
		}
	case "rate_limit_event":
		if r := e.RateLimit; r != nil {
			l := &Limit{}
			if w, ok := r.Windows["five_hour"]; ok {
				l.FiveHour, l.FiveHourReset = w.Utilization, time.Unix(w.ResetsAt, 0)
			}
			if w, ok := r.Windows["seven_day"]; ok {
				l.Week, l.WeekReset = w.Utilization, time.Unix(w.ResetsAt, 0)
			}
			if r.ResetsAt > 0 {
				c.reset = time.Unix(r.ResetsAt, 0)
			}
			c.denied = r.Status != "" && !strings.HasPrefix(r.Status, "allowed")
			c.limit = l
			c.w.emit(Progress{Phase: c.w.last.Phase, Part: c.w.last.Part, Words: c.w.last.Words,
				Thinking: c.w.last.Thinking, Limit: l})
		}
	case "result":
		c.result = &e
	}
}

func (claude) Run(ctx context.Context, r Request, progress func(Progress)) (Result, error) {
	basic := older.Load()
	res, err := runClaude(ctx, r, basic, progress)
	if err != nil && !basic && ctx.Err() == nil && strings.Contains(err.Error(), "unknown option") {
		older.Store(true)
		return runClaude(ctx, r, true, progress)
	}
	return res, err
}

func runClaude(ctx context.Context, r Request, basic bool, progress func(Progress)) (Result, error) {
	c := &claudeRun{w: newWatcher(progress), other: tail{n: 2000}}
	note, err := process(ctx, claudeArgs(r, basic), r.Prompt, r.Timeout, func(rd io.Reader) error {
		br := bufio.NewReaderSize(rd, 64<<10)
		for {
			line, err := br.ReadBytes('\n')
			if len(line) > 1 {
				c.handle(line)
			}
			if err == io.EOF {
				return nil
			}
			if err != nil {
				return err
			}
		}
	})
	e := c.result
	if e != nil && !e.IsError && err == nil {
		out := Result{Text: strings.TrimSpace(e.Result), Model: c.model, Cost: e.Cost,
			TokensIn: e.Usage.Input + e.Usage.CacheRead + e.Usage.CacheCreate, TokensOut: e.Usage.Output}
		if len(e.Structured) > 0 && string(e.Structured) != "null" {
			out.Text = string(e.Structured)
		}
		if out.Text != "" {
			return out, nil
		}
	}
	message := string(c.other.data)
	if e != nil && e.Result != "" {
		message = e.Result
	}
	fail := failure(err, message, note)
	if c.denied || e != nil && e.APIStatus == float64(429) {
		return Result{}, &LimitError{Message: fail.Error(), Reset: c.reset}
	}
	if l, ok := fail.(*LimitError); ok {
		l.Reset = c.reset
	}
	return Result{}, fail
}
