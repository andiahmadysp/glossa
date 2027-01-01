// Package run works through sections with an engine, several at a time, and reports what is
// happening. Only the coordinator goroutine touches the book's files; workers only call engines.
package run

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/andiahmadysp/glossa/internal/book"
	"github.com/andiahmadysp/glossa/internal/engine"
	"github.com/andiahmadysp/glossa/internal/glossary"
	"github.com/andiahmadysp/glossa/internal/prompt"
)

// Options for a run.
type Options struct {
	Engine    engine.Engine
	Model     string
	Effort    string
	Parallel  int
	Retries   int
	Timeout   time.Duration
	StopAt    int  // percent of the five hour limit at which to stop starting sections; 0 or 100 for never
	Wait      bool // wait for a limit to reset instead of stopping
	GlossOnly bool // words and sentences only
	Prompt    prompt.Options
}

// Kind of event.
type Kind int

// Events, in the order a section goes through them.
const (
	Started Kind = iota
	Working
	Retrying
	Finished
	Failed
	Waiting // for a usage limit to reset
	Ended   // always the last event
)

// Section identifies what an event is about.
type Section struct {
	ID, Label string
	Words     int
}

// Event is one thing that happened.
type Event struct {
	Kind     Kind
	Section  Section
	Attempt  int
	Progress engine.Progress
	Outcome  glossary.Outcome
	Result   engine.Result
	Elapsed  time.Duration
	Message  string    // Retrying, Failed, Waiting
	Until    time.Time // Waiting
	Summary  Summary   // Ended
}

// Why a run ended.
const (
	Completed = "completed"
	Stopped   = "stopped"
	AtLimit   = "limit"
	AtStop    = "usage" // the chosen usage percentage was reached
	Broken    = "error"
)

// Summary of a run.
type Summary struct {
	Done, Flagged, Failed, Left int
	TokensIn, TokensOut         int
	Cost                        float64
	Elapsed                     time.Duration
	Reason                      string
	Message                     string
	Reset                       time.Time
}

// Run is a run in progress.
type Run struct {
	Events <-chan Event
	Total  int

	events chan Event
	cancel context.CancelFunc
	pause  chan bool
	mu     sync.Mutex
	paused bool
}

// Pause stops new sections from starting. The ones in progress finish.
func (r *Run) Pause(on bool) {
	r.mu.Lock()
	r.paused = on
	r.mu.Unlock()
	select {
	case r.pause <- on:
	default:
	}
}

// Paused reports whether the run is paused.
func (r *Run) Paused() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.paused
}

// Stop ends the run now. Work in progress is thrown away; finished sections are saved.
func (r *Run) Stop() { r.cancel() }

// Pending lists the ids a plain run would process.
func Pending(b *book.Book, retryFlagged bool, limit int) ([]string, error) {
	s, err := b.Summary()
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, sec := range s.Sections {
		st := s.State.Status(sec.ID)
		if st == book.Pending || retryFlagged && st == book.Flagged {
			ids = append(ids, sec.ID)
		}
	}
	if limit > 0 && len(ids) > limit {
		ids = ids[:limit]
	}
	return ids, nil
}

// Outdated lists finished sections glossed under older rules, or every finished section.
func Outdated(b *book.Book, all bool, limit int) ([]string, error) {
	s, err := b.Summary()
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, sec := range s.Sections {
		st := s.State.Status(sec.ID)
		e := s.State.Sections[sec.ID]
		if (st == book.Done || st == book.Flagged) && (all || max(1, e.Gloss) < prompt.GlossVersion) {
			ids = append(ids, sec.ID)
		}
	}
	if limit > 0 && len(ids) > limit {
		ids = ids[:limit]
	}
	return ids, nil
}

// Start locks the book and begins. The caller must drain Events until it is closed.
func Start(ctx context.Context, b *book.Book, ids []string, o Options) (*Run, error) {
	sections, err := b.Sections()
	if err != nil {
		return nil, err
	}
	var queue []Section
	for _, id := range ids {
		s, _, err := book.Find(sections, id)
		if err != nil {
			return nil, err
		}
		queue = append(queue, Section{s.ID, s.Label, s.Words})
	}
	unlock, err := b.Lock()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	events := make(chan Event, 256)
	r := &Run{Events: events, Total: len(queue), events: events, cancel: cancel, pause: make(chan bool, 1)}
	o.Parallel = max(1, o.Parallel)
	o.Prompt.GlossOnly = o.GlossOnly
	c := &coordinator{run: r, book: b, opt: o, ctx: ctx, queue: queue,
		reports: make(chan report, 256), results: make(chan answer), started: time.Now()}
	go func() {
		defer close(events)
		defer cancel()
		c.loop()
		unlock()
		events <- Event{Kind: Ended, Summary: c.summary}
	}()
	return r, nil
}

type job struct {
	section  Section
	attempt  int
	feedback string
	keep     *answer // an earlier reply that was usable but flagged
}

type report struct {
	job      job
	progress engine.Progress
}

type answer struct {
	job     job
	result  engine.Result
	reply   glossary.Reply
	err     error
	elapsed time.Duration
}

type coordinator struct {
	run     *Run
	book    *book.Book
	opt     Options
	ctx     context.Context
	queue   []Section
	retries []job
	reports chan report
	results chan answer
	running int
	streak  int // failed sections in a row
	started time.Time
	summary Summary

	stop       string // set when no more sections should start
	resumeAt   time.Time
	limitReset time.Time
}

func (c *coordinator) emit(e Event) { c.run.events <- e }

func (c *coordinator) halt(reason, message string) {
	if c.stop == "" {
		c.stop, c.summary.Message = reason, message
	}
}

func (c *coordinator) next() (job, bool) {
	if len(c.retries) > 0 {
		j := c.retries[0]
		c.retries = c.retries[1:]
		return j, true
	}
	if len(c.queue) > 0 {
		s := c.queue[0]
		c.queue = c.queue[1:]
		return job{section: s, attempt: 1}, true
	}
	return job{}, false
}

func (c *coordinator) waiting() bool { return !c.resumeAt.IsZero() }

func (c *coordinator) loop() {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	done := c.ctx.Done()
	for {
		for c.stop == "" && !c.waiting() && !c.run.Paused() && c.running < c.opt.Parallel && c.ctx.Err() == nil {
			j, ok := c.next()
			if !ok {
				break
			}
			if err := c.dispatch(j); err != nil {
				c.halt(Broken, err.Error())
			}
		}
		left := len(c.queue) + len(c.retries)
		if c.running == 0 && (c.stop != "" || left == 0 || c.ctx.Err() != nil) {
			break
		}
		select {
		case r := <-c.reports:
			c.emit(Event{Kind: Working, Section: r.job.section, Attempt: r.job.attempt, Progress: r.progress})
			c.watchLimit(r.progress.Limit)
		case a := <-c.results:
			c.running--
			c.handle(a)
		case <-c.run.pause:
		case <-tick.C:
			// wall clock, so a computer that slept still wakes on time
			if c.waiting() && !time.Now().Round(0).Before(c.resumeAt) {
				c.resumeAt = time.Time{}
			}
		case <-done:
			done = nil
			c.resumeAt = time.Time{}
		}
	}
	for _, j := range c.retries {
		c.abandon(j)
	}
	c.summary.Left += len(c.queue)
	c.summary.Elapsed = time.Since(c.started)
	c.summary.Reset = c.limitReset
	switch {
	case c.ctx.Err() != nil:
		c.summary.Reason = Stopped
	case c.stop != "" && c.summary.Left > 0:
		c.summary.Reason = c.stop
	case c.summary.Failed > 0:
		c.summary.Reason = Broken
	default:
		c.summary.Reason = Completed
	}
}

// abandon gives up on a section that will not be tried again. A usable reply it already has is
// saved: it has been paid for.
func (c *coordinator) abandon(j job) {
	if j.keep != nil {
		c.apply(*j.keep)
		return
	}
	c.summary.Left++
}

// watchLimit holds back new sections once the chosen share of the five hour limit is used.
func (c *coordinator) watchLimit(l *engine.Limit) {
	if l == nil || c.opt.StopAt <= 0 || c.opt.StopAt >= 100 || l.FiveHour*100 < float64(c.opt.StopAt) {
		return
	}
	if len(c.queue)+len(c.retries) == 0 {
		return
	}
	c.limitReset = l.FiveHourReset
	message := fmt.Sprintf("5 hour limit is %.0f%% used, your stop point is %d%%", l.FiveHour*100, c.opt.StopAt)
	if c.opt.Wait && l.FiveHourReset.After(time.Now()) {
		c.wait(l.FiveHourReset, message)
		return
	}
	c.halt(AtStop, message)
}

func (c *coordinator) wait(until time.Time, message string) {
	until = until.Add(30 * time.Second)
	if until.After(c.resumeAt) {
		c.resumeAt = until
		c.emit(Event{Kind: Waiting, Until: until, Message: message})
	}
}

// dispatch builds the packet, which reads the book, then calls the engine in a goroutine.
func (c *coordinator) dispatch(j job) error {
	in, err := prompt.Read(c.book)
	if err != nil {
		return err
	}
	_, i, err := book.Find(in.Sections, j.section.ID)
	if err != nil {
		return err
	}
	packet := prompt.Build(in, i, c.opt.Prompt)
	if j.feedback != "" {
		packet += "\n" + j.feedback + "\n"
	}
	req := engine.Request{Prompt: packet, Schema: prompt.Schema(c.opt.Prompt), System: prompt.System,
		Model: c.opt.Model, Effort: c.opt.Effort, Timeout: c.opt.Timeout}
	c.running++
	c.emit(Event{Kind: Started, Section: j.section, Attempt: j.attempt})
	go func() {
		start := time.Now()
		res, err := c.opt.Engine.Run(c.ctx, req, func(p engine.Progress) {
			select {
			case c.reports <- report{j, p}:
			default: // progress is cosmetic, drop it rather than stall the engine
				if p.Limit != nil {
					c.reports <- report{j, p}
				}
			}
		})
		a := answer{job: j, result: res, err: err}
		if err == nil {
			a.reply, a.err = glossary.Parse(res.Text, c.opt.Prompt.Recap())
			if a.err != nil {
				a.err = fmt.Errorf("unreadable reply: %w", a.err)
			}
		}
		a.elapsed = time.Since(start)
		c.results <- a
	}()
	return nil
}

func (c *coordinator) retry(j job, message string) {
	j.attempt++
	c.emit(Event{Kind: Retrying, Section: j.section, Attempt: j.attempt, Message: message})
	c.retries = append(c.retries, j)
}

func (c *coordinator) handle(a answer) {
	c.summary.TokensIn += a.result.TokensIn
	c.summary.TokensOut += a.result.TokensOut
	c.summary.Cost += a.result.Cost
	if c.ctx.Err() != nil && a.err != nil {
		c.abandon(a.job)
		return
	}
	var limit *engine.LimitError
	var setup *engine.SetupError
	switch {
	case errors.As(a.err, &limit):
		c.retries = append(c.retries, a.job)
		c.limitReset = limit.Reset
		if c.opt.Wait && limit.Reset.After(time.Now()) {
			c.wait(limit.Reset, limit.Message)
		} else {
			c.halt(AtLimit, limit.Message)
		}
	case errors.As(a.err, &setup):
		c.retries = append(c.retries, a.job)
		c.halt(Broken, setup.Message)
	case a.err != nil:
		switch {
		case a.job.attempt <= c.opt.Retries:
			c.retry(a.job, a.err.Error())
		case a.job.keep != nil:
			c.apply(*a.job.keep)
		default:
			c.summary.Failed++
			c.streak++
			c.emit(Event{Kind: Failed, Section: a.job.section, Attempt: a.job.attempt, Message: a.err.Error(), Elapsed: a.elapsed})
			if c.streak >= 3 {
				c.halt(Broken, "3 sections failed in a row: "+a.err.Error())
			}
		}
	default:
		if c.opt.Prompt.Recap() && a.job.attempt == 1 && c.opt.Retries > 0 {
			issues := glossary.Check(a.reply.Recap, a.job.section.Words, c.opt.Prompt.Lang)
			if glossary.Failed(issues) {
				j := a.job
				keep := a
				j.keep = &keep
				var why []string
				for _, i := range issues {
					if i.Error {
						why = append(why, i.Message)
					}
				}
				j.feedback = fmt.Sprintf("An earlier reply was rejected: the recap was %s. Write the recap in %s, about %d words.",
					join(why), prompt.LangName(c.opt.Prompt.Lang), prompt.RecapTarget(j.section.Words))
				c.retry(j, join(why))
				return
			}
		}
		c.apply(a)
	}
}

func join(s []string) string {
	out := ""
	for i, v := range slices.Compact(s) {
		if i > 0 {
			out += ", "
		}
		out += v
	}
	return out
}

func (c *coordinator) apply(a answer) {
	model := a.result.Model
	if model == "" {
		model = c.opt.Model
	}
	out, err := glossary.Apply(c.book, a.job.section.ID, a.reply, c.opt.Prompt,
		glossary.Usage{Seconds: int(a.elapsed.Seconds() + 0.5), TokensIn: a.result.TokensIn, TokensOut: a.result.TokensOut, Model: model})
	if err != nil {
		c.summary.Failed++
		c.halt(Broken, "could not save: "+err.Error())
		c.emit(Event{Kind: Failed, Section: a.job.section, Message: err.Error()})
		return
	}
	c.streak = 0
	if out.Status == book.Flagged {
		c.summary.Flagged++
	} else {
		c.summary.Done++
	}
	c.emit(Event{Kind: Finished, Section: a.job.section, Attempt: a.job.attempt, Outcome: out, Result: a.result, Elapsed: a.elapsed})
}

// EstimateTokens projects the tokens the sections will use from what the finished sections of this
// book used. It is 0 until one of them has been measured.
func EstimateTokens(s book.Summary, ids []string) int {
	tokens, words, total := 0, 0, 0
	for _, sec := range s.Sections {
		if slices.Contains(ids, sec.ID) {
			total += sec.Words
		}
		if e := s.State.Sections[sec.ID]; e != nil && e.TokensIn+e.TokensOut > 0 {
			tokens += e.TokensIn + e.TokensOut
			words += sec.Words
		}
	}
	if words == 0 {
		return 0
	}
	return int(float64(tokens) / float64(words) * float64(total))
}

// Estimate guesses how long the sections will take, from earlier runs of this book.
func Estimate(s book.Summary, ids []string, parallel int) time.Duration {
	seconds, words := 0, 0
	for _, sec := range s.Sections {
		if e := s.State.Sections[sec.ID]; e != nil && e.Seconds > 0 {
			seconds += e.Seconds
			words += sec.Words
		}
	}
	perWord := 40.0 / 3000 // about 40 seconds for a full section
	if words > 0 {
		perWord = float64(seconds) / float64(words)
	}
	total := 0
	for _, sec := range s.Sections {
		if slices.Contains(ids, sec.ID) {
			total += sec.Words
		}
	}
	lanes := max(1, min(parallel, len(ids)))
	return time.Duration(float64(total) * perWord / float64(lanes) * float64(time.Second))
}
