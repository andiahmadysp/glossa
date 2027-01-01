package run_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/andiahmadysp/glossa/internal/app"
	"github.com/andiahmadysp/glossa/internal/book"
	"github.com/andiahmadysp/glossa/internal/config"
	"github.com/andiahmadysp/glossa/internal/engine"
	"github.com/andiahmadysp/glossa/internal/prompt"
	"github.com/andiahmadysp/glossa/internal/run"
	"github.com/andiahmadysp/glossa/internal/testbook"
)

func newBook(t *testing.T, chapters int) *book.Book {
	t.Helper()
	var docs []testbook.Doc
	for i := 1; i <= chapters; i++ {
		docs = append(docs, testbook.Chapter(i, 600))
	}
	c := config.Default()
	c.Library, c.Language = t.TempDir(), "id"
	t.Setenv("GLOSSA_HOME", "")
	a := app.App{Config: c}
	d, err := a.Prepare(app.AddOptions{Path: testbook.EPUB(t, "T", "A", nil, docs...)})
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := a.Save(d)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// script answers each call with the next step.
type script struct {
	mu    sync.Mutex
	calls []engine.Request
	step  func(n int, r engine.Request, progress func(engine.Progress)) (string, error)
}

func (s *script) Name() string { return "script" }

func (s *script) Run(ctx context.Context, r engine.Request, progress func(engine.Progress)) (engine.Result, error) {
	s.mu.Lock()
	s.calls = append(s.calls, r)
	n := len(s.calls)
	s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return engine.Result{}, err
	}
	text, err := s.step(n, r, progress)
	return engine.Result{Text: text, TokensIn: 10, TokensOut: 5}, err
}

func reply(words int) string {
	return fmt.Sprintf(`{"recap":"%s selesai.","gist":"Gist.","words":[],"sentences":[],"names":[]}`, strings.Repeat("kata ", words))
}

func options(e engine.Engine) run.Options {
	return run.Options{Engine: e, Parallel: 2, Retries: 2, Timeout: time.Minute, Prompt: prompt.Options{Lang: "id", Sentences: true}}
}

func collect(t *testing.T, r *run.Run, each func(run.Event)) ([]run.Event, run.Summary) {
	t.Helper()
	var all []run.Event
	timeout := time.After(20 * time.Second)
	for {
		select {
		case e, ok := <-r.Events:
			if !ok {
				last := all[len(all)-1]
				if last.Kind != run.Ended {
					t.Fatal("the last event must be Ended")
				}
				return all, last.Summary
			}
			all = append(all, e)
			if each != nil {
				each(e)
			}
		case <-timeout:
			t.Fatal("the run did not end")
		}
	}
}

func start(t *testing.T, b *book.Book, o run.Options) *run.Run {
	t.Helper()
	ids, err := run.Pending(b, false, 0)
	if err != nil {
		t.Fatal(err)
	}
	r, err := run.Start(context.Background(), b, ids, o)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestAllSections(t *testing.T) {
	b := newBook(t, 5)
	s := &script{step: func(int, engine.Request, func(engine.Progress)) (string, error) { return reply(100), nil }}
	r := start(t, b, options(s))
	if _, err := run.Start(context.Background(), b, nil, options(s)); err == nil {
		t.Fatal("a second run on the same book must be refused")
	}
	_, sum := collect(t, r, nil)
	if sum.Reason != run.Completed || sum.Done != 5 || sum.TokensIn != 50 {
		t.Fatalf("%+v", sum)
	}
	state, _ := b.State()
	if state.Status("s005") != book.Done || state.Sections["s001"].Gist != "Gist." {
		t.Fatalf("%+v", state.Sections["s001"])
	}
	if left, _ := run.Pending(b, false, 0); len(left) != 0 {
		t.Fatal(left)
	}
	// later sections see what happened earlier. Only the two that start together have nothing to see.
	// s.calls is in the order the goroutines ran, which is not the order of the sections.
	blind := 0
	for _, call := range s.calls {
		if !strings.Contains(call.Prompt, "] Gist.") {
			blind++
		}
	}
	if blind != 2 {
		t.Fatalf("%d packets without the story so far, want the first two", blind)
	}
}

func TestRetryThenFail(t *testing.T) {
	b := newBook(t, 5)
	s := &script{step: func(int, engine.Request, func(engine.Progress)) (string, error) { return "not json", nil }}
	o := options(s)
	o.Parallel = 1
	events, sum := collect(t, start(t, b, o), nil)
	if sum.Reason != run.Broken || sum.Failed != 3 || sum.Left != 2 {
		t.Fatalf("%+v", sum)
	}
	retries := 0
	for _, e := range events {
		if e.Kind == run.Retrying {
			retries++
		}
	}
	if retries != 6 || len(s.calls) != 9 {
		t.Fatalf("retries %d calls %d", retries, len(s.calls))
	}
}

func TestShortRecapAskedAgain(t *testing.T) {
	b := newBook(t, 3)
	s := &script{step: func(n int, r engine.Request, _ func(engine.Progress)) (string, error) {
		if strings.Contains(r.Prompt, "An earlier reply was rejected") {
			return reply(90), nil
		}
		return reply(2), nil
	}}
	o := options(s)
	o.Parallel = 1
	_, sum := collect(t, start(t, b, o), nil)
	if sum.Done != 3 || sum.Flagged != 0 || len(s.calls) != 6 {
		t.Fatalf("%+v, %d calls", sum, len(s.calls))
	}
}

func TestFlaggedReplyKeptWhenSecondTryFails(t *testing.T) {
	b := newBook(t, 3)
	s := &script{step: func(n int, r engine.Request, _ func(engine.Progress)) (string, error) {
		if strings.Contains(r.Prompt, "rejected") {
			return "", errors.New("broken pipe")
		}
		return reply(2), nil
	}}
	o := options(s)
	o.Parallel, o.Retries = 1, 1
	_, sum := collect(t, start(t, b, o), nil)
	if sum.Flagged != 3 || sum.Failed != 0 {
		t.Fatalf("%+v", sum)
	}
}

func TestLimitStopsAndResumes(t *testing.T) {
	b := newBook(t, 4)
	s := &script{step: func(n int, _ engine.Request, _ func(engine.Progress)) (string, error) {
		if n > 1 {
			return "", &engine.LimitError{Message: "usage limit", Reset: time.Now().Add(time.Hour)}
		}
		return reply(100), nil
	}}
	o := options(s)
	o.Parallel = 1
	_, sum := collect(t, start(t, b, o), nil)
	if sum.Reason != run.AtLimit || sum.Done != 1 || sum.Left != 3 || sum.Reset.IsZero() {
		t.Fatalf("%+v", sum)
	}
	if left, _ := run.Pending(b, false, 0); len(left) != 3 {
		t.Fatal(left)
	}
}

func TestStopAtUsage(t *testing.T) {
	b := newBook(t, 4)
	s := &script{step: func(_ int, _ engine.Request, progress func(engine.Progress)) (string, error) {
		progress(engine.Progress{Phase: engine.Writing, Limit: &engine.Limit{FiveHour: 0.97, FiveHourReset: time.Now().Add(time.Hour)}})
		time.Sleep(50 * time.Millisecond)
		return reply(100), nil
	}}
	o := options(s)
	o.Parallel, o.StopAt = 1, 95
	_, sum := collect(t, start(t, b, o), nil)
	if sum.Reason != run.AtStop || sum.Done != 1 || sum.Left != 3 {
		t.Fatalf("%+v", sum)
	}
}

func TestStopThrowsAwayWorkInProgress(t *testing.T) {
	b := newBook(t, 4)
	release := make(chan struct{})
	s := &script{step: func(int, engine.Request, func(engine.Progress)) (string, error) {
		<-release
		return "", context.Canceled
	}}
	r := start(t, b, options(s))
	var once sync.Once
	_, sum := collect(t, r, func(e run.Event) {
		if e.Kind == run.Started {
			once.Do(func() { r.Stop(); close(release) })
		}
	})
	if sum.Reason != run.Stopped || sum.Done != 0 || sum.Left != 4 {
		t.Fatalf("%+v", sum)
	}
	unlock, err := b.Lock()
	if err != nil {
		t.Fatal("the lock must be released:", err)
	}
	unlock()
}

func TestPause(t *testing.T) {
	b := newBook(t, 3)
	s := &script{step: func(int, engine.Request, func(engine.Progress)) (string, error) { return reply(100), nil }}
	o := options(s)
	o.Parallel = 1
	r := start(t, b, o)
	r.Pause(true)
	started, done := 0, make(chan struct{})
	time.AfterFunc(300*time.Millisecond, func() { close(done); r.Pause(false) })
	_, sum := collect(t, r, func(e run.Event) {
		if e.Kind == run.Started {
			select {
			case <-done:
			default:
				started++
			}
		}
	})
	if started > 1 || sum.Done != 3 {
		t.Fatalf("started %d while paused, %+v", started, sum)
	}
}

func TestWordsOnlyMarksDone(t *testing.T) {
	b := newBook(t, 3)
	s := &script{step: func(int, engine.Request, func(engine.Progress)) (string, error) { return `{"words":[]}`, nil }}
	o := options(s)
	o.GlossOnly = true
	_, sum := collect(t, start(t, b, o), nil)
	state, _ := b.State()
	if sum.Done != 3 || state.Status("s002") != book.Done || b.Recap("s002") != "" {
		t.Fatalf("%+v %v", sum, state.Status("s002"))
	}
	if strings.Contains(s.calls[0].Schema, "recap") {
		t.Fatal("no recap should be asked for")
	}
}

func TestNoRecapKeepsNamesAndStory(t *testing.T) {
	b := newBook(t, 3)
	s := &script{step: func(int, engine.Request, func(engine.Progress)) (string, error) {
		return `{"gist":"A door.","words":[],"names":[{"name":"Mira","note":"A girl."}]}`, nil
	}}
	o := options(s)
	o.Prompt.NoRecap = true
	_, sum := collect(t, start(t, b, o), nil)
	state, _ := b.State()
	names, _ := b.Names()
	if sum.Done != 3 || len(s.calls) != 3 || len(names) != 1 || b.Recap("s002") != "" || state.Sections["s002"].Gist != "A door." {
		t.Fatalf("%+v, %d calls, names %v", sum, len(s.calls), names)
	}
	if schema := s.calls[0].Schema; strings.Contains(schema, "recap") || !strings.Contains(schema, `"names"`) {
		t.Fatal(schema)
	}
	if strings.Contains(s.calls[0].Prompt, "Write the recap in") {
		t.Fatal("the prompt still asks for a recap")
	}
}

// A reply that was only flagged is not thrown away when the second try meets a limit.
func TestFlaggedReplySavedWhenLimitHits(t *testing.T) {
	b := newBook(t, 3)
	s := &script{step: func(n int, r engine.Request, _ func(engine.Progress)) (string, error) {
		if strings.Contains(r.Prompt, "rejected") {
			return "", &engine.LimitError{Message: "usage limit"}
		}
		return reply(2), nil
	}}
	o := options(s)
	o.Parallel = 1
	_, sum := collect(t, start(t, b, o), nil)
	if sum.Reason != run.AtLimit || sum.Flagged != 1 || sum.Left != 2 {
		t.Fatalf("%+v", sum)
	}
	state, _ := b.State()
	if state.Status("s001") != book.Flagged || b.Recap("s001") == "" {
		t.Fatal("the first reply was lost:", state.Status("s001"))
	}
}

func TestTokensProjectedFromFinishedSections(t *testing.T) {
	s := book.Summary{Sections: []book.Section{{ID: "s001", Words: 1000}, {ID: "s002", Words: 3000}, {ID: "s003", Words: 500}}}
	if got := run.EstimateTokens(s, []string{"s002", "s003"}); got != 0 {
		t.Errorf("without a measurement: %d", got)
	}
	s.State.Entry("s001").TokensIn, s.State.Entry("s001").TokensOut = 4000, 1000
	if got := run.EstimateTokens(s, []string{"s002", "s003"}); got != 17500 {
		t.Errorf("got %d, want 5 tokens a word for 3500 words", got)
	}
}
