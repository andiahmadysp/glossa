// Package cli is the command line: every screen action is also a command, for scripts and for
// AI sessions. Results go to stdout, problems to stderr.
package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/andiahmadysp/glossa/internal/app"
	"github.com/andiahmadysp/glossa/internal/book"
	"github.com/andiahmadysp/glossa/internal/config"
	"github.com/andiahmadysp/glossa/internal/importer"
	"github.com/andiahmadysp/glossa/internal/update"
)

// Exit codes.
const (
	OK      = 0
	Failure = 1
	Usage   = 2
	Limit   = 3 // stopped by a usage limit, run again later
)

type env struct {
	ctx     context.Context
	in      io.Reader
	out     io.Writer
	errOut  io.Writer
	tty     bool // stdout and stdin are a terminal
	errTTY  bool // and so is stderr
	version string
	colour  bool
	app     app.App
	first   bool // no settings file yet
}

func (e *env) paint(code, s string) string {
	if !e.colour {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}

func (e *env) bold(s string) string   { return e.paint("1", s) }
func (e *env) dim(s string) string    { return e.paint("2", s) }
func (e *env) yellow(s string) string { return e.paint("33", s) }
func (e *env) red(s string) string    { return e.paint("31", s) }

func (e *env) printf(format string, a ...any) { fmt.Fprintf(e.out, format, a...) }

// usageError is a wrong invocation.
type usageError struct{ message string }

func (u usageError) Error() string { return u.message }

// exit ends a command with a code without printing anything more.
type exit int

func (x exit) Error() string { return fmt.Sprintf("exit %d", int(x)) }

type command struct {
	name, args, about, example string
	flags                      func(f *flag.FlagSet) func(e *env, args []string) error
}

// parse accepts flags before, between and after the other arguments.
func parse(f *flag.FlagSet, args []string) ([]string, error) {
	var rest []string
	for {
		if err := f.Parse(args); err != nil {
			return nil, err
		}
		left := f.Args()
		if len(left) == 0 {
			return rest, nil
		}
		// everything after "--" is an argument
		if n := len(args) - len(left); n > 0 && args[n-1] == "--" {
			return append(rest, left...), nil
		}
		rest, args = append(rest, left[0]), left[1:]
	}
}

func isTerminal(f *os.File) bool {
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

// Main runs one command and returns the exit code.
func Main(ctx context.Context, args []string, version string) int {
	tty := isTerminal(os.Stdout) && isTerminal(os.Stdin)
	e := &env{ctx: ctx, in: os.Stdin, out: os.Stdout, errOut: os.Stderr, tty: tty, errTTY: isTerminal(os.Stderr),
		colour: isTerminal(os.Stdout) && os.Getenv("NO_COLOR") == "" && os.Getenv("TERM") != "dumb"}
	return e.run(args, version)
}

func (e *env) run(args []string, version string) int {
	cfg, exists, err := config.Load()
	if err != nil {
		fmt.Fprintf(e.errOut, "glossa: cannot read the settings, using the defaults: %v\n", err)
	}
	e.version = version
	e.app, e.first = app.App{Config: cfg, Version: version}, !exists
	update.Tidy()

	if len(args) == 0 {
		if e.tty {
			args = []string{"open"}
		} else {
			args = []string{"help"}
		}
	}
	name := args[0]
	switch name {
	case "-h", "--help":
		name = "help"
	case "-v", "--version", "version":
		e.printf("glossa %s\n", version)
		return OK
	case "ls":
		name = "list"
	}
	if name == "help" {
		if len(args) > 1 && args[1] != "help" && args[1] != "version" {
			topic := args[1]
			if topic == "ls" {
				topic = "list"
			}
			c, ok := find(topic)
			if !ok {
				fmt.Fprintf(e.errOut, "glossa: unknown command %q. Run: glossa help\n", args[1])
				return Usage
			}
			f := flag.NewFlagSet(c.name, flag.ContinueOnError)
			c.flags(f)
			e.commandHelp(c, f)
			return OK
		}
		e.help()
		return OK
	}
	c, ok := find(name)
	if !ok {
		// `glossa book.epub` adds it
		file := app.CleanPath(name)
		if info, err := os.Stat(file); err == nil && (!info.IsDir() || importer.IsFolder(file)) {
			c, _ = find("add")
			args = append([]string{"add"}, args...)
		} else {
			fmt.Fprintf(e.errOut, "glossa: unknown command %q. Run: glossa help\n", name)
			return Usage
		}
	}
	f := flag.NewFlagSet(c.name, flag.ContinueOnError)
	f.SetOutput(io.Discard)
	action := c.flags(f)
	rest, err := parse(f, args[1:])
	if errors.Is(err, flag.ErrHelp) {
		e.commandHelp(c, f)
		return OK
	}
	if err != nil {
		fmt.Fprintf(e.errOut, "glossa %s: %v. Run: glossa help %s\n", c.name, err, c.name)
		return Usage
	}
	notice := e.lookForUpdate(c.name)
	defer notice()
	err = action(e, rest)
	var usage usageError
	var code exit
	switch {
	case err == nil:
		return OK
	case errors.As(err, &code):
		return int(code)
	case errors.As(err, &usage):
		fmt.Fprintf(e.errOut, "glossa %s: %s\nusage: glossa %s %s\n", c.name, usage.message, c.name, c.args)
		return Usage
	}
	fmt.Fprintf(e.errOut, "%s %v\n", e.red("glossa:"), err)
	return Failure
}

// lookForUpdate asks, alongside the command, whether a newer release is out. The function it
// returns says so on stderr once the command is done. Only a person at a terminal is told, and
// the screens have their own notice.
func (e *env) lookForUpdate(command string) func() {
	screens := command == "open" || command == "setup" || command == "review"
	// config may be the command that turns the notice off
	if screens || command == "update" || command == "config" || !e.tty || !e.errTTY || !update.Released(e.version) || !update.Allowed(e.app.Config.UpdateCheck) {
		return func() {}
	}
	found := make(chan string, 1)
	go func() {
		ctx, cancel := context.WithTimeout(e.ctx, 2*time.Second)
		defer cancel()
		found <- update.GitHub.Check(ctx, e.app.UpdateCache(), time.Now())
	}()
	return func() {
		if latest := <-found; update.Newer(latest, e.version) {
			fmt.Fprintf(e.errOut, "\n%s\n", e.dim(fmt.Sprintf("glossa %s is out, you have %s. Update with: glossa update",
				strings.TrimPrefix(latest, "v"), strings.TrimPrefix(e.version, "v"))))
		}
	}
}

func find(name string) (command, bool) {
	for _, c := range commands {
		if c.name == name {
			return c, true
		}
	}
	return command{}, false
}

func (e *env) help() {
	e.printf("%s turns a book you own into an EPUB with word help and recaps,\nusing the AI command line tool you already sign in to.\n\n", e.bold("glossa"))
	e.printf("Run %s alone for the interactive screens, or use a command:\n\n", e.bold("glossa"))
	for _, c := range commands {
		if c.about != "" {
			e.printf("  %-14s %s\n", c.name, c.about)
		}
	}
	e.printf("\nExamples:\n  glossa add walden.epub\n  glossa run walden --limit 3\n  glossa build walden --open\n")
	e.printf("\nHelp for one command: glossa help <command>\n")
}

// placeholders name the value of the flags that take one.
var placeholders = map[string]string{"book": " BOOK", "limit": " N", "engine": " NAME", "model": " NAME",
	"effort": " LEVEL", "parallel": " N", "retries": " N", "timeout": " TIME", "stop-at": " PERCENT",
	"title": " TEXT", "author": " TEXT", "lang": " CODE", "name": " FOLDER", "target-words": " N",
	"dir": " PATH", "out": " FILE", "file": " FILE"}

func (e *env) commandHelp(c command, f *flag.FlagSet) {
	e.printf("glossa %s %s\n\n%s\n", c.name, c.args, c.about)
	first := true
	f.VisitAll(func(fl *flag.Flag) {
		if first {
			e.printf("\nOptions:\n")
			first = false
		}
		def := ""
		if fl.DefValue != "" && fl.DefValue != "false" && fl.DefValue != "0" && fl.DefValue != "0s" && fl.DefValue != "-1" {
			def = " (default " + fl.DefValue + ")"
		}
		name := "--" + fl.Name
		switch fl.Name {
		case "b": // listed with --book
			return
		case "book":
			name = "-b, --book"
		}
		e.printf("  %-22s %s%s\n", name+placeholders[fl.Name], fl.Usage, def)
	})
	if c.example != "" {
		e.printf("\nExample:\n  %s\n", strings.ReplaceAll(c.example, "\n", "\n  "))
	}
}

// book resolves an optional book argument.
func (e *env) book(args []string) (*book.Book, error) {
	if len(args) > 1 {
		return nil, usageError{"too many arguments"}
	}
	name := ""
	if len(args) == 1 {
		name = args[0]
	}
	return e.app.Find(name)
}

// ask reads y or n. Without a terminal the answer is no.
func (e *env) ask(question string) bool {
	if !e.tty {
		return false
	}
	fmt.Fprintf(e.errOut, "%s [y/N] ", question)
	var answer string
	_, _ = fmt.Fscanln(e.in, &answer)
	return strings.EqualFold(answer, "y") || strings.EqualFold(answer, "yes")
}
