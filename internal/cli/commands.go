package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/andiahmadysp/glossa/internal/app"
	"github.com/andiahmadysp/glossa/internal/book"
	"github.com/andiahmadysp/glossa/internal/config"
	"github.com/andiahmadysp/glossa/internal/engine"
	"github.com/andiahmadysp/glossa/internal/epub"
	"github.com/andiahmadysp/glossa/internal/glossary"
	"github.com/andiahmadysp/glossa/internal/prompt"
	"github.com/andiahmadysp/glossa/internal/run"
	"github.com/andiahmadysp/glossa/internal/tui"
	"github.com/andiahmadysp/glossa/internal/update"
)

var commands []command

func init() {
	commands = []command{
		{name: "open", about: "the interactive screens (same as running glossa alone)", flags: openCmd(tui.AtHome)},
		{name: "setup", about: "choose engine, language and words again", flags: openCmd(tui.AtSetup)},
		{name: "add", args: "FILE", about: "start a book from an EPUB or TXT", example: "glossa add walden.epub --preview", flags: addCmd},
		{name: "list", about: "all books and their progress", flags: listCmd},
		{name: "status", args: "[BOOK]", about: "progress of one book", example: "glossa status walden --json", flags: statusCmd},
		{name: "run", args: "[BOOK]", about: "process pending sections; safe to stop and resume", example: "glossa run walden --limit 3\nglossa run walden --wait", flags: runCmd(false)},
		{name: "gloss", args: "[BOOK]", about: "mark words again in finished sections, recaps untouched", flags: runCmd(true)},
		{name: "review", args: "[BOOK]", about: "read recaps and words, correct them", flags: reviewCmd},
		{name: "build", args: "[BOOK]", about: "write the EPUB", example: "glossa build walden --open", flags: buildCmd},
		{name: "attach", args: "[BOOK] FILE.epub", about: "keep the original EPUB with a book, for its cover and layout", example: "glossa attach walden ~/Downloads/walden.epub", flags: attachCmd},
		{name: "cover", args: "[BOOK] FILE", about: "set the cover from a picture or an EPUB", example: "glossa cover walden walden.jpg", flags: coverCmd},
		{name: "export", args: "[BOOK]", about: "write the marked words as Anki cards", flags: exportCmd},
		{name: "known", args: "[add|remove|list|import] [WORD|FILE]...", about: "words never to mark", example: "glossa known add lintel sojourner\nglossa known import my-words.txt", flags: knownCmd},
		{name: "check", args: "[ID]...", about: "run the recap checks again", flags: checkCmd},
		{name: "redo", args: "ID... | --all", about: "send sections back to pending", flags: redoCmd},
		{name: "next", args: "[ID]", about: "print the work packet for a section", flags: nextCmd},
		{name: "submit", args: "[ID]", about: "apply a JSON reply to a section", example: "glossa submit s003 --file reply.json", flags: submitCmd},
		{name: "remove", args: "BOOK", about: "delete a book and everything made for it", flags: removeCmd},
		{name: "config", args: "[list|get KEY|set KEY VALUE|path|reset]", about: "read and change settings", example: "glossa config set language es", flags: configCmd},
		{name: "doctor", about: "check that everything is ready", flags: doctorCmd},
		{name: "update", about: "get the newest glossa", example: "glossa update --check", flags: updateCmd},
		{name: "install-skill", about: "install the Claude Code skill", flags: skillCmd},
		{name: "home", about: "print the library folder", flags: homeCmd},
	}
}

func openCmd(at int) func(*flag.FlagSet) func(*env, []string) error {
	return func(*flag.FlagSet) func(*env, []string) error {
		return func(e *env, args []string) error {
			if len(args) > 0 {
				return usageError{"no arguments expected"}
			}
			if !e.tty {
				return errors.New("the interactive screens need a terminal. Run glossa help for commands")
			}
			return tui.Run(e.ctx, e.app, at, nil, e.first && at == tui.AtHome)
		}
	}
}

func writeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

// ------------------------------------------------------------------- add

func addCmd(f *flag.FlagSet) func(*env, []string) error {
	var o app.AddOptions
	f.StringVar(&o.Title, "title", "", "book title (default: from the file)")
	f.StringVar(&o.Author, "author", "", "author (default: from the file)")
	f.StringVar(&o.Lang, "lang", "", "language of the help, such as id, es or ja")
	f.StringVar(&o.Name, "name", "", "folder name in the library (default: the title)")
	f.IntVar(&o.Target, "target-words", 0, "preferred words per section")
	preview := f.Bool("preview", false, "show how the file would be split, write nothing")
	force := f.Bool("force", false, "import a book that is already in the library again")
	asJSON := f.Bool("json", false, "machine readable output")
	dir := f.String("dir", "", "library folder (default: ~/Glossa or $GLOSSA_HOME)")
	return func(e *env, args []string) error {
		if len(args) != 1 {
			return usageError{"give one EPUB or TXT file"}
		}
		if *dir != "" {
			os.Setenv("GLOSSA_HOME", *dir)
		}
		o.Path = args[0]
		d, err := e.app.Prepare(o)
		if err != nil {
			return err
		}
		var kept int
		if !*preview {
			if d.Existing && !*force {
				note := "Use --force to import it again; finished sections that did not change are kept"
				if d.Drops > 0 {
					note = fmt.Sprintf("This file would drop the finished work of %s: use --name to keep both, or --force to replace it", count(d.Drops, "section"))
				}
				return fmt.Errorf("%q is already in your library. %s", d.Slug, note)
			}
			if _, kept, err = e.app.Save(d); err != nil {
				return err
			}
		}
		if *asJSON {
			type row struct {
				ID    string `json:"id"`
				Label string `json:"label"`
				Words int    `json:"words"`
			}
			rows := make([]row, len(d.Sections))
			for i, s := range d.Sections {
				rows[i] = row{s.ID, s.Label, s.Words}
			}
			return writeJSON(e.out, map[string]any{"title": d.Title, "author": d.Author, "book": d.Slug, "language": d.Lang,
				"words": d.Words, "method": d.Report.Method, "saved": !*preview, "sections": rows})
		}
		e.sections(d)
		switch {
		case *preview:
			e.printf("\n%s\n", e.dim("Preview only, nothing written. Run again without --preview to add the book."))
		default:
			if kept > 0 {
				e.printf("Kept the finished work of %s.\n", count(kept, "section"))
			}
			e.printf("\nAdded. Try a few sections first:  glossa run %s --limit 3\n", d.Slug)
		}
		return nil
	}
}

func (e *env) sections(d *app.Draft) {
	author := ""
	if d.Author != "" {
		author = " by " + d.Author
	}
	e.printf("%s%s\n%s\n\n", e.bold(d.Title), author, e.dim(d.Root))
	list := d.Sections
	for i, s := range list {
		if len(list) > 24 && i == 12 {
			e.printf("%s\n", e.dim(fmt.Sprintf("  ... %d more ...", len(list)-18)))
		}
		if len(list) > 24 && i >= 12 && i < len(list)-6 {
			continue
		}
		e.printf("  %s  %6d  %s\n", e.dim(s.ID), s.Words, s.Label)
	}
	e.printf("\n%s, %s, split by %s\n", count(len(list), "section"), count(d.Words, "word"), d.Report.Method)
	if d.Report.DroppedWords > 0 {
		e.printf("%s\n", e.yellow(fmt.Sprintf("Left out %d words of front and back matter.", d.Report.DroppedWords)))
	}
	for _, n := range d.Report.Notes[:min(6, len(d.Report.Notes))] {
		e.printf("%s\n", e.dim(n))
	}
	if skipped := d.Report.Skipped; len(skipped) > 0 {
		var names []string
		for _, s := range skipped[:min(8, len(skipped))] {
			names = append(names, s[0]+" ("+s[1]+")")
		}
		e.printf("%s\n", e.dim("Skipped files: "+strings.Join(names, ", ")))
	}
}

// ------------------------------------------------------------------ status

type bookStatus struct {
	Book     string   `json:"book"`
	Title    string   `json:"title"`
	Author   string   `json:"author"`
	Language string   `json:"language"`
	Words    int      `json:"words"`
	Sections int      `json:"sections"`
	Done     int      `json:"done"`
	Flagged  int      `json:"flagged"`
	Pending  int      `json:"pending"`
	Next     string   `json:"next,omitempty"`
	Engine   string   `json:"engine,omitempty"`
	Path     string   `json:"path"`
	Issues   []string `json:"issues,omitempty"`
}

func statusOf(s book.Summary) bookStatus {
	p := s.Progress()
	out := bookStatus{Book: s.Book.Folder(), Title: s.Meta.Title, Author: s.Meta.Author, Language: s.Meta.Lang,
		Words: s.Words, Sections: p.Total, Done: p.Done, Flagged: p.Flagged, Pending: p.Pending,
		Engine: s.Meta.Engine, Path: s.Book.Root}
	if n, ok := s.Next(); ok {
		out.Next = n.ID
	}
	for _, sec := range s.Sections {
		if s.State.Status(sec.ID) == book.Flagged {
			out.Issues = append(out.Issues, sec.ID+": "+strings.Join(s.State.Sections[sec.ID].Issues, "; "))
		}
	}
	return out
}

func bar(done, total int) string {
	const width = 24
	n := 0
	if total > 0 {
		n = done * width / total
	}
	return strings.Repeat("━", n) + strings.Repeat("─", width-n)
}

func (e *env) bookLine(s bookStatus) {
	author := ""
	if s.Author != "" {
		author = ", " + s.Author
	}
	e.printf("%s%s  %s\n", e.bold(s.Title), author, e.dim("["+s.Book+"]"))
	note := ""
	if s.Flagged > 0 {
		note = e.yellow(fmt.Sprintf(", %d to check", s.Flagged))
	}
	e.printf("%s  %d of %d%s\n", bar(s.Done+s.Flagged, s.Sections), s.Done+s.Flagged, s.Sections, note)
}

func listCmd(f *flag.FlagSet) func(*env, []string) error {
	asJSON := f.Bool("json", false, "machine readable output")
	return func(e *env, args []string) error {
		if len(args) > 0 {
			return usageError{"no arguments expected"}
		}
		return e.list(*asJSON)
	}
}

func (e *env) list(asJSON bool) error {
	sums, errs := e.app.Library().Summaries()
	for _, err := range errs {
		fmt.Fprintf(e.errOut, "glossa: cannot read %v\n", err)
	}
	out := []bookStatus{}
	for _, s := range sums {
		out = append(out, statusOf(s))
	}
	if asJSON {
		return writeJSON(e.out, out)
	}
	if len(out) == 0 {
		e.printf("No books yet. Add one with: glossa add <file.epub>\n")
	}
	for i, s := range out {
		if i > 0 {
			e.printf("\n")
		}
		e.bookLine(s)
	}
	return nil
}

func statusCmd(f *flag.FlagSet) func(*env, []string) error {
	asJSON := f.Bool("json", false, "machine readable output")
	return func(e *env, args []string) error {
		b, err := e.book(args)
		if err != nil {
			if len(args) == 0 {
				return e.list(*asJSON)
			}
			return err
		}
		sum, err := b.Summary()
		if err != nil {
			return err
		}
		s := statusOf(sum)
		if *asJSON {
			return writeJSON(e.out, s)
		}
		e.bookLine(s)
		if next, ok := sum.Next(); ok {
			e.printf("\nNext: %s  %s  %d words\n", next.ID, next.Label, next.Words)
			ids, err := run.Pending(b, false, 0)
			if err != nil {
				return err
			}
			if tokens := run.EstimateTokens(sum, ids); tokens > 0 {
				e.printf("About %d tokens to finish, going by the sections done so far.\n", tokens)
			}
		}
		for _, issue := range s.Issues[:min(8, len(s.Issues))] {
			e.printf("%s\n", e.yellow(issue))
		}
		if s.Pending == 0 && s.Flagged == 0 {
			e.printf("\nAll sections done. Build with: glossa build %s\n", s.Book)
		}
		return nil
	}
}

// --------------------------------------------------------------------- run

func runCmd(regloss bool) func(*flag.FlagSet) func(*env, []string) error {
	return func(f *flag.FlagSet) func(*env, []string) error {
		o := app.RunFlags{Regloss: regloss}
		limit := f.Int("limit", 0, "stop after this many sections")
		f.StringVar(&o.Engine, "engine", "", "AI tool: "+strings.Join(engine.Names(), ", "))
		f.StringVar(&o.Model, "model", "", "model name passed to the engine")
		f.StringVar(&o.Effort, "effort", "", "low, medium or high (claude)")
		f.IntVar(&o.Parallel, "parallel", 0, "sections at once")
		f.IntVar(&o.Retries, "retries", -1, "extra tries when a reply cannot be used")
		f.Var(waitFor{&o.Timeout}, "timeout", "give up on a section after this long, such as 600 or 10m")
		f.IntVar(&o.StopAt, "stop-at", 0, "pause when this percent of the 5 hour limit is used; 100 never")
		f.BoolVar(&o.Wait, "wait", false, "when a limit is reached, wait for it to reset and continue")
		plain := f.Bool("plain", false, "one line per event instead of the live view")
		var all, retryFlagged *bool
		if regloss {
			all = f.Bool("all", false, "every finished section, not only outdated ones")
		} else {
			retryFlagged = f.Bool("retry-flagged", false, "also redo sections that need a check")
		}
		return func(e *env, args []string) error {
			b, err := e.book(args)
			if err != nil {
				return err
			}
			var ids []string
			if regloss {
				ids, err = run.Outdated(b, *all, *limit)
			} else {
				ids, err = run.Pending(b, *retryFlagged, *limit)
			}
			if err != nil {
				return err
			}
			if len(ids) == 0 {
				e.printf("Nothing to do.\n")
				return nil
			}
			var summary run.Summary
			if e.tty && !*plain {
				res, err := tui.RunSections(e.ctx, e.app, b, ids, o)
				if err != nil {
					return err
				}
				summary = res.Summary
			} else if summary, err = e.runPlain(b, ids, o); err != nil {
				return err
			}
			switch {
			case summary.Reason == run.AtLimit || summary.Reason == run.AtStop:
				return exit(Limit)
			case summary.Reason != run.Completed:
				return exit(Failure)
			}
			return nil
		}
	}
}

// runPlain logs one line per event, for pipes and logs.
func (e *env) runPlain(b *book.Book, ids []string, f app.RunFlags) (run.Summary, error) {
	var none run.Summary
	o, err := e.app.RunOptions(b, f)
	if err != nil {
		return none, err
	}
	used, err := e.app.RememberEngine(b, o.Engine.Name())
	if err != nil {
		return none, err
	}
	if used != "" {
		fmt.Fprintf(e.errOut, "note: earlier sections used %s, so the voice may differ\n", used)
	}
	r, err := run.Start(e.ctx, b, ids, o)
	if err != nil {
		return none, err
	}
	e.printf("%s with %s. Ctrl-C any time; finished sections are saved.\n", count(r.Total, "section"), o.Engine.Name())
	finished := 0
	for ev := range r.Events {
		s := ev.Section
		switch ev.Kind {
		case run.Started:
			e.printf("%s  start   %s\n", s.ID, s.Label)
		case run.Retrying:
			e.printf("%s  retry   %s\n", s.ID, ev.Message)
		case run.Finished:
			finished++
			tag := "done "
			if ev.Outcome.Status == book.Flagged {
				tag = "check"
			}
			e.printf("%s  %s   %s, %s, %s  (%d/%d)\n", s.ID, tag, count(ev.Outcome.Added.Words, "word"),
				count(ev.Outcome.Added.Sentences, "sentence"), ev.Elapsed.Round(time.Second), finished, r.Total)
			for _, i := range ev.Outcome.Issues {
				e.printf("      %s\n", i)
			}
		case run.Failed:
			fmt.Fprintf(e.errOut, "%s  failed  %s\n", s.ID, ev.Message)
		case run.Waiting:
			e.printf("waiting until %s: %s\n", ev.Until.Format("15:04"), ev.Message)
		case run.Ended:
			sum := ev.Summary
			e.printf("%s: %d done, %d to check, %d failed, %d left, %s", sum.Reason, sum.Done, sum.Flagged, sum.Failed,
				sum.Left, sum.Elapsed.Round(time.Second))
			if sum.TokensIn+sum.TokensOut > 0 {
				e.printf(", %d tokens in, %d out", sum.TokensIn, sum.TokensOut)
			}
			e.printf("\n")
			if sum.Message != "" {
				fmt.Fprintf(e.errOut, "%s\n", sum.Message)
			}
			if !sum.Reset.IsZero() && sum.Left > 0 {
				e.printf("limit resets at %s\n", sum.Reset.Format(time.RFC3339))
			}
			return sum, nil
		}
	}
	return none, errors.New("the run ended without a summary")
}

// ----------------------------------------------------------- review / build

func reviewCmd(*flag.FlagSet) func(*env, []string) error {
	return func(e *env, args []string) error {
		b, err := e.book(args)
		if err != nil {
			return err
		}
		if !e.tty {
			return errors.New("review needs a terminal")
		}
		return tui.Run(e.ctx, e.app, tui.AtReview, b, false)
	}
}

func buildCmd(f *flag.FlagSet) func(*env, []string) error {
	out := f.String("out", "", "output file (default: out/<Title>.epub in the book folder)")
	validate := f.Bool("validate", false, "check the file with epubcheck")
	open := f.Bool("open", false, "open the file when done")
	noOpen := f.Bool("no-open", false, "do not open, whatever the settings say")
	clean := f.Bool("clean", false, "build a plain book from the text, not a copy of the original")
	return func(e *env, args []string) error {
		b, err := e.book(args)
		if err != nil {
			return err
		}
		if *clean {
			e.app.Config.Layout = epub.LayoutClean
		}
		st, err := e.app.Build(b, *out)
		if err != nil {
			return err
		}
		e.printf("Built %s\n", st.Path)
		e.printf("%s\n", e.dim(fmt.Sprintf("%s, %s, %s marked, %s, %s", count(st.Sections, "section"),
			count(st.Recaps, "recap"), count(st.Words, "word"), count(st.Sentences, "sentence"), count(st.Names, "name"))))
		wanted := st.Sections
		if e.app.Config.Recaps == epub.RecapsBefore {
			wanted-- // the last one would open a section that does not exist
		}
		if e.app.Config.Recaps != epub.Off && st.Recaps < wanted {
			e.printf("%s\n", e.yellow("Some sections have no recap yet."))
		}
		if st.Unplaced > 0 {
			e.printf("%s\n", e.yellow(count(st.Unplaced, "paragraph")+" not found in the original file, so without notes."))
		}
		meta, err := b.Meta()
		if err != nil {
			return err
		}
		if !*clean && app.NeedsSource(b, meta) {
			e.printf("%s\n", e.yellow("The original EPUB is not kept with this book, so its layout and pictures are missing."))
			e.printf("Add it with: glossa attach %s FILE.epub\n", b.Folder())
		}
		if *validate {
			if _, err := exec.LookPath("epubcheck"); err != nil {
				return errors.New("epubcheck is not installed")
			}
			output, err := exec.Command("epubcheck", st.Path).CombinedOutput()
			if err != nil {
				e.printf("%s", output)
				if st.Layout == epub.LayoutOriginal {
					return errors.New("epubcheck found problems. They may come from the original file; --clean builds without it")
				}
				return errors.New("epubcheck found problems")
			}
			e.printf("epubcheck: no errors\n")
		}
		if *open || e.app.Config.OpenAfter && !*noOpen && e.tty {
			return app.Open(st.Path)
		}
		return nil
	}
}

// bookAndFile reads "[BOOK] FILE".
func (e *env) bookAndFile(args []string) (*book.Book, string, error) {
	if len(args) < 1 || len(args) > 2 {
		return nil, "", usageError{"give a file, with the book before it if you have several"}
	}
	b, err := e.book(args[:len(args)-1])
	return b, args[len(args)-1], err
}

func attachCmd(*flag.FlagSet) func(*env, []string) error {
	return func(e *env, args []string) error {
		b, file, err := e.bookAndFile(args)
		if err != nil {
			return err
		}
		found, err := e.app.Attach(b, file)
		if err != nil {
			return err
		}
		e.printf("Kept the original with %s: %d of %d paragraphs found.\n", b.Folder(), found.Found, found.Total)
		if !found.Cover {
			e.printf("%s\n", e.yellow("That file has no cover. Set one with: glossa cover "+b.Folder()+" PICTURE"))
		}
		e.printf("Now: glossa build %s\n", b.Folder())
		return nil
	}
}

func coverCmd(*flag.FlagSet) func(*env, []string) error {
	return func(e *env, args []string) error {
		b, file, err := e.bookAndFile(args)
		if err != nil {
			return err
		}
		if err := e.app.SetCover(b, file); err != nil {
			return err
		}
		e.printf("Cover set. Now: glossa build %s\n", b.Folder())
		return nil
	}
}

func exportCmd(f *flag.FlagSet) func(*env, []string) error {
	out := f.String("out", "", "output file (default: in the book's out folder)")
	return func(e *env, args []string) error {
		b, err := e.book(args)
		if err != nil {
			return err
		}
		path, n, err := e.app.Anki(b, *out)
		if err != nil {
			return err
		}
		e.printf("%s written to %s\nImport it in Anki with File, Import.\n", count(n, "card"), path)
		return nil
	}
}

func knownCmd(*flag.FlagSet) func(*env, []string) error {
	return func(e *env, args []string) error {
		lib := e.app.Library()
		sub := "list"
		if len(args) > 0 {
			sub, args = args[0], args[1:]
		}
		switch sub {
		case "list":
			var words []string
			for w := range lib.Known() {
				words = append(words, w)
			}
			slices.Sort(words)
			for _, w := range words {
				e.printf("%s\n", w)
			}
			return nil
		case "add", "remove":
			if len(args) == 0 {
				return usageError{"give one or more words"}
			}
			n, err := lib.SetKnown(sub == "add", args...)
			if err != nil {
				return err
			}
			e.printf("%s changed. Build again to apply.\n", count(n, "word"))
			return nil
		case "import":
			if len(args) != 1 {
				return usageError{"give one text file with one word per line"}
			}
			data, err := os.ReadFile(app.CleanPath(args[0]))
			if err != nil {
				return err
			}
			var words []string
			for _, line := range strings.Split(string(data), "\n") {
				if w, _, _ := strings.Cut(line, "\t"); !strings.HasPrefix(w, "#") {
					words = append(words, strings.TrimSpace(w))
				}
			}
			n, err := lib.SetKnown(true, words...)
			if err != nil {
				return err
			}
			e.printf("%s added.\n", count(n, "word"))
			return nil
		}
		return usageError{"use add, remove, list or import"}
	}
}

// ----------------------------------------------------------- check / redo

func checkCmd(f *flag.FlagSet) func(*env, []string) error {
	name := bookFlag(f)
	return func(e *env, args []string) error {
		b, err := e.app.Find(*name)
		if err != nil {
			return err
		}
		unlock, err := b.Lock()
		if err != nil {
			return err
		}
		defer unlock()
		sum, err := b.Summary()
		if err != nil {
			return err
		}
		for _, id := range args {
			if _, _, err := book.Find(sum.Sections, id); err != nil {
				return err
			}
		}
		state := sum.State
		checked, found := 0, 0
		for _, s := range sum.Sections {
			if len(args) > 0 && !slices.Contains(args, s.ID) {
				continue
			}
			recap := b.Recap(s.ID)
			if recap == "" || state.Status(s.ID) == book.Pending {
				continue
			}
			checked++
			issues := glossary.Check(recap, s.Words, sum.Meta.Lang)
			entry := state.Entry(s.ID)
			entry.Status, entry.Issues = book.Done, nil
			if glossary.Failed(issues) {
				entry.Status = book.Flagged
			}
			if len(issues) > 0 {
				found++
				e.printf("%s  %s\n", s.ID, s.Label)
				for _, i := range issues {
					entry.Issues = append(entry.Issues, i.String())
					e.printf("      %s\n", i)
				}
			}
		}
		if err := b.SaveState(state); err != nil {
			return err
		}
		switch {
		case checked == 0:
			e.printf("Nothing to check. No recap has been written yet.\n")
		case found == 0:
			e.printf("All clear.\n")
		default:
			e.printf("\n%s with notes. Redo with: glossa redo <id>\n", count(found, "section"))
		}
		return nil
	}
}

func redoCmd(f *flag.FlagSet) func(*env, []string) error {
	name := bookFlag(f)
	all := f.Bool("all", false, "every section")
	yes := f.Bool("yes", false, "do not ask before resetting every section")
	return func(e *env, args []string) error {
		if len(args) == 0 && !*all {
			return usageError{"give section ids, or --all"}
		}
		b, err := e.app.Find(*name)
		if err != nil {
			return err
		}
		ids := args
		if *all {
			secs, err := b.Sections()
			if err != nil {
				return err
			}
			ids = nil
			for _, s := range secs {
				ids = append(ids, s.ID)
			}
			if !*yes && !e.ask(fmt.Sprintf("Delete all %d recaps of %s and process them again?", len(ids), b.Folder())) {
				return errors.New("nothing changed (use --yes to confirm without a prompt)")
			}
		}
		if err := e.app.Redo(b, ids); err != nil {
			return err
		}
		e.printf("Pending again: %s.\n", count(len(ids), "section"))
		return nil
	}
}

// ------------------------------------------------------------- next / submit

// section picks the section by id, or the next pending one.
func section(b *book.Book, args []string) (book.Section, bool, error) {
	sum, err := b.Summary()
	if err != nil {
		return book.Section{}, false, err
	}
	if len(args) == 1 {
		s, _, err := book.Find(sum.Sections, args[0])
		return s, true, err
	}
	if len(args) > 1 {
		return book.Section{}, false, usageError{"too many arguments"}
	}
	s, ok := sum.Next()
	return s, ok, nil
}

func (e *env) promptOptions(b *book.Book) (prompt.Options, error) {
	meta, err := b.Meta()
	if err != nil {
		return prompt.Options{}, err
	}
	return e.app.PromptOptions(meta.Lang), nil
}

func nextCmd(f *flag.FlagSet) func(*env, []string) error {
	name := bookFlag(f)
	return func(e *env, args []string) error {
		b, err := e.app.Find(*name)
		if err != nil {
			return err
		}
		sec, ok, err := section(b, args)
		if err != nil {
			return err
		}
		if !ok {
			fmt.Fprintln(e.errOut, "all sections done")
			return nil
		}
		o, err := e.promptOptions(b)
		if err != nil {
			return err
		}
		in, err := prompt.Read(b)
		if err != nil {
			return err
		}
		_, i, err := book.Find(in.Sections, sec.ID)
		if err != nil {
			return err
		}
		e.printf("%s", prompt.Build(in, i, o))
		return nil
	}
}

func submitCmd(f *flag.FlagSet) func(*env, []string) error {
	name := bookFlag(f)
	file := f.String("file", "", "reply file (default: stdin)")
	return func(e *env, args []string) error {
		b, err := e.app.Find(*name)
		if err != nil {
			return err
		}
		sec, ok, err := section(b, args)
		if err != nil {
			return err
		}
		if !ok {
			return errors.New("nothing pending")
		}
		var raw []byte
		if *file != "" {
			raw, err = os.ReadFile(*file)
		} else {
			raw, err = io.ReadAll(e.in)
		}
		if err != nil {
			return err
		}
		o, err := e.promptOptions(b)
		if err != nil {
			return err
		}
		reply, err := glossary.Parse(string(raw), o.Recap())
		if err != nil {
			return err
		}
		unlock, err := b.Lock()
		if err != nil {
			return err
		}
		defer unlock()
		out, err := glossary.Apply(b, sec.ID, reply, o, glossary.Usage{})
		if err != nil {
			return err
		}
		e.printf("%s  %s  %d word recap, %s, %s, %s\n", sec.ID, out.Status, out.RecapWords,
			count(out.Added.Words, "word"), count(out.Added.Sentences, "sentence"), count(out.Added.Names, "name"))
		for _, i := range out.Issues {
			e.printf("      %s\n", i)
		}
		return nil
	}
}

// ------------------------------------------------------------------ others

func removeCmd(f *flag.FlagSet) func(*env, []string) error {
	yes := f.Bool("yes", false, "do not ask")
	return func(e *env, args []string) error {
		if len(args) != 1 {
			return usageError{"name the book to remove"}
		}
		b, err := e.app.Find(args[0])
		if err != nil {
			return err
		}
		if !*yes && !e.ask(fmt.Sprintf("Delete %s and everything in it? This cannot be undone.", b.Root)) {
			return errors.New("nothing removed (use --yes to confirm without a prompt)")
		}
		if err := e.app.Remove(b); err != nil {
			return err
		}
		e.printf("Removed %s\n", b.Root)
		return nil
	}
}

func configCmd(f *flag.FlagSet) func(*env, []string) error {
	asJSON := f.Bool("json", false, "machine readable output")
	return func(e *env, args []string) error {
		sub := "list"
		if len(args) > 0 {
			sub, args = args[0], args[1:]
		}
		c := e.app.Config
		setting := func(key string) (config.Setting, error) {
			s, ok := config.Find(key)
			if !ok {
				return s, usageError{fmt.Sprintf("unknown setting %q. See: glossa config list", key)}
			}
			return s, nil
		}
		switch sub {
		case "list":
			if *asJSON {
				return writeJSON(e.out, c)
			}
			group := ""
			for _, s := range config.Settings {
				if s.Group != group {
					if group != "" {
						e.printf("\n")
					}
					group = s.Group
					e.printf("%s\n", e.bold(group))
				}
				e.printf("  %-17s %-22s %s\n", s.Key, s.Get(c), e.dim(s.Help))
			}
			return nil
		case "get":
			if len(args) != 1 {
				return usageError{"name one setting"}
			}
			s, err := setting(args[0])
			if err != nil {
				return err
			}
			e.printf("%s\n", s.Get(c))
			return nil
		case "set":
			if len(args) < 2 {
				return usageError{"give a setting and its value"}
			}
			s, err := setting(args[0])
			if err != nil {
				return err
			}
			if s.Key == "engine" && args[1] != c.Engine {
				c.Model = ""
			}
			if err := s.Set(&c, strings.Join(args[1:], " ")); err != nil {
				return usageError{err.Error()}
			}
			return config.Save(c)
		case "path":
			e.printf("%s\n", config.Path())
			return nil
		case "reset":
			return config.Reset()
		}
		return usageError{"use list, get, set, path or reset"}
	}
}

func doctorCmd(f *flag.FlagSet) func(*env, []string) error {
	test := f.Bool("test", false, "make one small call to the selected engine")
	return func(e *env, args []string) error {
		ok := true
		for _, c := range e.app.Doctor() {
			detail := c.Detail
			if !c.OK {
				if c.Required {
					ok, detail = false, e.yellow(detail)
				} else {
					detail = e.dim(detail)
				}
			}
			e.printf("  %-13s %s\n", c.Name, detail)
		}
		if *test && ok {
			res, err := e.app.TestEngine(e.ctx)
			if err != nil {
				return err
			}
			e.printf("  %-13s answered, %d tokens\n", "test", res.TokensIn+res.TokensOut)
		}
		if !ok {
			return exit(Failure)
		}
		return nil
	}
}

func skillCmd(*flag.FlagSet) func(*env, []string) error {
	return func(e *env, args []string) error {
		path, backup, err := app.InstallSkill()
		if err != nil {
			return err
		}
		e.printf("Installed %s\n", path)
		if backup != "" {
			e.printf("The skill that was there is now %s\n", backup)
		}
		return nil
	}
}

func homeCmd(*flag.FlagSet) func(*env, []string) error {
	return func(e *env, args []string) error {
		e.printf("%s\n", e.app.Config.LibraryDir())
		return nil
	}
}

// bookFlag adds --book and its short form -b.
func bookFlag(f *flag.FlagSet) *string {
	name := f.String("book", "", "book (default: the one you are in, or the only one)")
	f.StringVar(name, "b", "", "the same as --book")
	return name
}

// waitFor is a duration flag that also takes a plain number of seconds.
type waitFor struct{ d *time.Duration }

func (w waitFor) String() string { return "" }

func (w waitFor) Set(s string) error {
	if n, err := strconv.Atoi(s); err == nil {
		s = strconv.Itoa(n) + "s"
	}
	d, err := time.ParseDuration(s)
	if err == nil && d <= 0 {
		err = errors.New("must be more than zero")
	}
	*w.d = d
	return err
}

// count writes a number with its noun.
func count(n int, noun string) string {
	if n != 1 {
		noun += "s"
	}
	return fmt.Sprintf("%d %s", n, noun)
}

func updateCmd(f *flag.FlagSet) func(*env, []string) error {
	check := f.Bool("check", false, "only say whether there is a newer version")
	return func(e *env, args []string) error {
		if len(args) > 0 {
			return usageError{"takes no arguments"}
		}
		if !update.Released(e.version) {
			return errors.New("this glossa was built from source (" + e.version + "). Update it with git pull and go build, " +
				"or: go install github.com/andiahmadysp/glossa@latest")
		}
		ctx, cancel := context.WithTimeout(e.ctx, 5*time.Minute)
		defer cancel()
		latest, err := update.GitHub.Latest(ctx)
		if err != nil {
			return fmt.Errorf("cannot look for a new version: %w", err)
		}
		have, newest := strings.TrimPrefix(e.version, "v"), strings.TrimPrefix(latest, "v")
		switch {
		case !update.Newer(latest, e.version):
			e.printf("glossa %s is the newest version.\n", have)
		case *check:
			e.printf("glossa %s is out, you have %s. Update with: glossa update\n", newest, have)
		default:
			e.printf("Downloading glossa %s...\n", newest)
			if err := update.GitHub.Install(ctx, latest); err != nil {
				return err
			}
			e.printf("Updated from %s to %s.\n", have, newest)
		}
		return nil
	}
}
