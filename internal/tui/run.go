package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/andiahmadysp/glossa/internal/app"
	"github.com/andiahmadysp/glossa/internal/book"
	"github.com/andiahmadysp/glossa/internal/engine"
	"github.com/andiahmadysp/glossa/internal/run"
)

// Result is how a run from the command line ended.
type Result struct{ Summary run.Summary }

type active struct {
	section  run.Section
	attempt  int
	progress engine.Progress
	since    time.Time
}

type entry struct {
	section run.Section
	tag     string // done, check, retry, failed, waiting
	detail  string
	took    time.Duration
}

// job is the run in progress, kept while the reader looks at other screens.
type job struct {
	run     *run.Run
	book    *book.Book
	title   string
	flags   app.RunFlags
	engine  string
	model   string
	gloss   bool
	cells   []cell
	index   map[string]int
	words   map[string]int // words per section of this run
	active  []*active
	log     []entry
	total   int
	done    int
	flagged int
	failed  int
	started time.Time
	beat    int

	limit               *engine.Limit
	tokensIn, tokensOut int
	spent               time.Duration // sum of section durations, for the estimate
	spentWords          int
	guess               time.Duration
	until               time.Time // waiting for a limit to reset
	ended               bool
	summary             run.Summary
	quitting            bool
}

type eventMsg struct {
	job   *job
	event run.Event
	ok    bool
}

func (j *job) wait() tea.Cmd {
	return func() tea.Msg {
		e, ok := <-j.run.Events
		return eventMsg{j, e, ok}
	}
}

// begin starts a run and returns the commands that follow it.
func (m *Model) begin(b *book.Book, ids []string, f app.RunFlags) (tea.Cmd, error) {
	if m.running() {
		return nil, fmt.Errorf("%s is still being processed. Wait for it or stop it first", m.job.title)
	}
	sum, err := b.Summary()
	if err != nil {
		return nil, err
	}
	o, err := m.app.RunOptions(b, f)
	if err != nil {
		return nil, err
	}
	used, err := m.app.RememberEngine(b, o.Engine.Name())
	if err != nil {
		return nil, err
	}
	r, err := run.Start(context.Background(), b, ids, o)
	if err != nil {
		return nil, err
	}
	j := &job{run: r, book: b, title: sum.Meta.Title, flags: f, engine: o.Engine.Name(), model: o.Model,
		gloss: o.GlossOnly, index: map[string]int{}, words: map[string]int{}, total: len(ids), started: time.Now(),
		guess: run.Estimate(sum, ids, o.Parallel)}
	if j.gloss && !f.Regloss {
		j.guess = j.guess * 3 / 4
	}
	for i, s := range sum.Sections {
		j.index[s.ID] = i
		state := pendingCell
		switch sum.State.Status(s.ID) {
		case book.Done:
			state = doneCell
		case book.Flagged:
			state = flaggedCell
		}
		if slices.Contains(ids, s.ID) {
			state = pendingCell
			j.words[s.ID] = s.Words
		}
		j.cells = append(j.cells, state)
	}
	m.job = j
	if used != "" {
		j.log = append(j.log, entry{tag: "note", detail: "earlier sections used " + used + ", so the voice may differ"})
	}
	return tea.Batch(j.wait(), tick()), nil
}

// startRun begins a run and shows it.
func (m *Model) startRun(b *book.Book, ids []string, f app.RunFlags) tea.Cmd {
	cmd, err := m.begin(b, ids, f)
	if err != nil {
		return m.fail(err)
	}
	return tea.Batch(m.push(&runScreen{}), cmd)
}

func (j *job) find(id string) *active {
	for _, a := range j.active {
		if a.section.ID == id {
			return a
		}
	}
	return nil
}

func (j *job) drop(id string) {
	j.active = slices.DeleteFunc(j.active, func(a *active) bool { return a.section.ID == id })
}

func (j *job) set(id string, c cell) {
	if i, ok := j.index[id]; ok {
		j.cells[i] = c
	}
}

func (j *job) add(e entry) { j.log = append(j.log, e) }

func (j *job) apply(e run.Event) {
	id := e.Section.ID
	switch e.Kind {
	case run.Started:
		j.until = time.Time{}
		j.drop(id)
		j.active = append(j.active, &active{section: e.Section, attempt: e.Attempt, since: time.Now(),
			progress: engine.Progress{Phase: engine.Starting}})
		j.set(id, runningCell)
	case run.Working:
		if e.Progress.Limit != nil {
			j.limit = e.Progress.Limit
		}
		if a := j.find(id); a != nil {
			if e.Progress.Model != "" {
				j.model = e.Progress.Model
			}
			if e.Progress.Phase != "" {
				a.progress = e.Progress
			}
		}
	case run.Retrying:
		j.drop(id)
		j.set(id, pendingCell)
		j.add(entry{section: e.Section, tag: "retry", detail: e.Message})
	case run.Finished:
		j.drop(id)
		j.tokensIn += e.Result.TokensIn
		j.tokensOut += e.Result.TokensOut
		j.spent += e.Elapsed
		j.spentWords += e.Section.Words
		parts := []string{plural(e.Outcome.Added.Words, "word")}
		if e.Outcome.Added.Sentences > 0 {
			parts = append(parts, plural(e.Outcome.Added.Sentences, "sentence"))
		}
		if e.Outcome.Added.Names > 0 {
			parts = append(parts, plural(e.Outcome.Added.Names, "name"))
		}
		tag, detail := "done", strings.Join(parts, ", ")
		if e.Outcome.Status == book.Flagged {
			j.flagged++
			j.set(id, flaggedCell)
			tag = "check"
			for _, i := range e.Outcome.Issues {
				if i.Error {
					detail = "recap " + i.Message
					break
				}
			}
		} else {
			j.done++
			j.set(id, doneCell)
		}
		j.add(entry{section: e.Section, tag: tag, detail: detail, took: e.Elapsed})
	case run.Failed:
		j.drop(id)
		j.failed++
		j.set(id, pendingCell)
		j.add(entry{section: e.Section, tag: "failed", detail: e.Message, took: e.Elapsed})
	case run.Waiting:
		j.until = e.Until
		j.add(entry{tag: "waiting", detail: e.Message})
	case run.Ended:
		j.summary, j.ended = e.Summary, true
		for _, a := range j.active {
			j.set(a.section.ID, pendingCell)
		}
		j.active = nil
	}
}

func (m *Model) handleEvent(msg eventMsg) tea.Cmd {
	j := msg.job
	if !msg.ok {
		return nil
	}
	j.apply(msg.event)
	if msg.event.Kind != run.Ended {
		return j.wait()
	}
	if j.quitting || m.inline {
		m.quit = true
		return tea.Quit
	}
	if _, ok := m.top().(*runScreen); !ok {
		return tea.Batch(m.say(j.title+": "+j.headline()), m.focusTop())
	}
	return nil
}

// remaining guesses the time left, from this run once it has a few sections behind it.
func (j *job) remaining() time.Duration {
	left := 0
	for id, w := range j.words {
		if c := j.cells[j.index[id]]; c == pendingCell || c == runningCell {
			left += w
		}
	}
	if j.spentWords == 0 {
		return max(0, j.guess-time.Since(j.started))
	}
	perWord := float64(j.spent) / float64(j.spentWords)
	lanes := max(1, min(len(j.active), j.total-j.done-j.flagged))
	return time.Duration(perWord * float64(left) / float64(lanes))
}

func (j *job) headline() string {
	s := j.summary
	finished := plural(s.Done+s.Flagged, "section")
	switch s.Reason {
	case run.Completed:
		out := fmt.Sprintf("Finished %s in %s.", finished, span(s.Elapsed))
		if s.Flagged > 0 {
			out += fmt.Sprintf(" %d to check.", s.Flagged)
		}
		return out
	case run.Stopped:
		return fmt.Sprintf("Stopped. %s saved.", finished)
	case run.AtLimit:
		out := fmt.Sprintf("Your usage limit is reached. %s saved, %d left.", finished, s.Left)
		if !s.Reset.IsZero() {
			out += " It resets at " + clock(s.Reset) + "."
		}
		return out
	case run.AtStop:
		return fmt.Sprintf("Paused: %s. %s saved, %d left.", s.Message, finished, s.Left)
	}
	out := fmt.Sprintf("Stopped after %s.", finished)
	if s.Message != "" {
		out += " " + s.Message
	} else if s.Failed > 0 {
		out += " " + plural(s.Failed, "section") + " failed."
	}
	return out
}

func phase(p engine.Progress) string {
	switch p.Phase {
	case engine.Thinking:
		if p.Thinking > 0 {
			return "thinking, " + kilo(p.Thinking) + " tokens"
		}
		return "thinking"
	case engine.Writing:
		switch p.Part {
		case "recap":
			return "writing the recap"
		case "words":
			if p.Words > 0 {
				return "marking words, " + number(p.Words) + " so far"
			}
			return "marking words"
		case "sentences":
			return "explaining sentences"
		case "names":
			return "noting names"
		}
		return "writing"
	}
	return "starting"
}

// runScreen shows the job.
type runScreen struct{}

func (r *runScreen) update(m *Model, msg tea.Msg) tea.Cmd {
	key, ok := msg.(tea.KeyPressMsg)
	j := m.job
	if !ok || j == nil {
		return nil
	}
	if !j.ended {
		switch key.String() {
		case "p", "space":
			j.run.Pause(!j.run.Paused())
		case "s":
			if m.inline {
				j.quitting = true
			}
			m.confirm("Stop now? Work in progress is thrown away; finished sections are saved.", func(m *Model) tea.Cmd {
				j.run.Stop()
				return nil
			})
		case "w":
			if !j.flags.Wait {
				j.flags.Wait = true
				return m.say("This run does not wait yet. Stop and start it again with wait, or let it stop at the limit")
			}
		case "esc", "q":
			if !m.inline {
				return m.pop()
			}
		}
		return nil
	}
	again := func(wait bool) tea.Cmd {
		ids, err := run.Pending(j.book, false, 0)
		if j.flags.Regloss {
			ids, err = run.Outdated(j.book, false, 0)
		}
		if err != nil {
			return m.fail(err)
		}
		if len(ids) == 0 {
			return m.say("Nothing left to process")
		}
		f := j.flags
		f.Wait = f.Wait || wait
		cmd, err := m.begin(j.book, ids, f)
		if err != nil {
			return m.fail(err)
		}
		return cmd
	}
	switch key.String() {
	case "enter":
		if j.summary.Left > 0 || j.summary.Failed > 0 {
			return again(false)
		}
		return m.pop()
	case "w":
		if j.summary.Reason == run.AtLimit || j.summary.Reason == run.AtStop {
			return again(true)
		}
	case "b":
		return m.build(j.book)
	case "r":
		return m.replace(&review{book: j.book})
	case "o":
		return m.openBuilt(j.book)
	case "esc", "q":
		return m.pop()
	}
	return nil
}

func (r *runScreen) hints(m *Model) []hint {
	j := m.job
	if j == nil {
		return nil
	}
	if !j.ended {
		pause := "pause"
		if j.run.Paused() {
			pause = "resume"
		}
		h := []hint{{"p", pause}, {"s", "stop"}}
		if !m.inline {
			h = append(h, hint{"esc", "back, keeps running"})
		}
		return h
	}
	var h []hint
	if j.summary.Left > 0 || j.summary.Failed > 0 {
		h = append(h, hint{"enter", "process the rest"})
	}
	if j.summary.Reason == run.AtLimit || j.summary.Reason == run.AtStop {
		h = append(h, hint{"w", "wait for the reset, then continue"})
	}
	return append(h, hint{"b", "build EPUB"}, hint{"r", "read results"}, hint{"esc", "back"})
}

func (r *runScreen) view(m *Model, width, height int) string {
	j := m.job
	if j == nil {
		return ""
	}
	right := ""
	switch {
	case j.ended:
	case !j.until.IsZero():
		right = "waiting until " + clock(j.until)
	case j.run.Paused():
		right = "paused"
	case j.remaining() > 0:
		right = about(j.remaining()) + " left"
	}
	model := j.model
	if model == "" {
		model = "default model"
	}
	what := j.engine + ", " + model
	if model == j.engine || strings.HasPrefix(model, j.engine+"-") { // "claude-sonnet-5" already says which tool
		what = model
	}
	if j.flags.Regloss {
		what = "marking words again, " + what
	}
	out := []string{between(bold.Render(j.title), dim.Render(right), width), dim.Render(what), ""}

	count := fmt.Sprintf("%d of %d", j.done+j.flagged, j.total)
	out = append(out, edge(j.cells, width-len(count)-2, j.beat%2 == 1)+"  "+count, "")
	if j.ended {
		if m.inline { // the last frame stays in the scrollback
			return strings.Join(append(out, j.final(width, height-len(out))...), "\n")
		}
		style := bold
		if j.summary.Reason == run.Broken {
			style = bad
		}
		for _, l := range wrap(j.headline(), width) {
			out = append(out, style.Render(l))
		}
		out = append(out, "")
	}

	for _, a := range j.active {
		status := phase(a.progress)
		if a.attempt > 1 {
			status = "second try, " + status
		}
		out = append(out, sectionRow(width, a.section.ID, a.section.Label, accent.Render(status), time.Since(a.since)))
	}
	if len(j.active) > 0 {
		out = append(out, "")
	}

	var foot []string
	if j.limit != nil {
		s := fmt.Sprintf("5 hour limit %.0f%% used, week %.0f%%", j.limit.FiveHour*100, j.limit.Week*100)
		if j.limit.FiveHour >= 0.85 || j.limit.Week >= 0.85 {
			s = warn.Render(s)
		} else {
			s = dim.Render(s)
		}
		foot = append(foot, s)
	}
	if j.tokensIn+j.tokensOut > 0 {
		foot = append(foot, dim.Render(kilo(j.tokensIn)+" tokens in, "+kilo(j.tokensOut)+" out"))
	}

	room := height - len(out) - len(foot) - 1
	for i := len(j.log) - 1; i >= 0 && room > 0; i-- { // newest first
		out = append(out, j.log[i].line(width))
		room--
	}
	if len(foot) > 0 {
		out = append(out, "", strings.Join(foot, "   "))
	}
	return strings.Join(out, "\n")
}

// sectionRow is one section in the run view: id, name, what happened, and how long it took.
func sectionRow(width int, id, label, status string, took time.Duration) string {
	left := dim.Render(pad(id, 6)) + pad(label, max(10, min(34, width/3))) + "  " + status
	t := ""
	if took > 0 {
		t = dim.Render(span(took))
	}
	return between(left, t, width)
}

func (e entry) line(width int) string {
	tag := pad(e.tag, 8)
	switch e.tag {
	case "check", "waiting":
		tag = warn.Render(tag)
	case "failed":
		tag = bad.Render(tag)
	default:
		tag = dim.Render(tag)
	}
	if e.section.ID == "" {
		return fit(tag+dim.Render(e.detail), width)
	}
	return sectionRow(width, e.section.ID, e.section.Label, tag+dim.Render(e.detail), e.took)
}

// final closes a run started from the command line: the log in the order it happened, cut to
// the window except for problems, then how it ended.
func (j *job) final(width, height int) []string {
	head := wrap(j.headline(), width)
	room := max(3, height-len(head)-4)
	keep := make([]bool, len(j.log))
	for i := len(j.log) - 1; i >= 0; i-- {
		problem := j.log[i].tag == "check" || j.log[i].tag == "failed"
		if problem || room > 0 {
			keep[i], room = true, room-1
		}
	}
	var out []string
	cut := 0
	for i, e := range j.log {
		if keep[i] {
			out = append(out, e.line(width))
		} else {
			cut++
		}
	}
	if cut > 0 {
		out = append([]string{dim.Render(plural(cut, "earlier line") + " not shown")}, out...)
	}
	if len(out) > 0 {
		out = append(out, "")
	}
	for _, l := range head {
		out = append(out, bold.Render(l))
	}
	if j.tokensIn+j.tokensOut > 0 {
		out = append(out, dim.Render(kilo(j.tokensIn)+" tokens in, "+kilo(j.tokensOut)+" out"))
	}
	return out
}
