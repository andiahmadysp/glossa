// Command glossa turns a book you own into an EPUB with word help and recaps, using the AI
// command line tool you already sign in to.
package main

import (
	"context"
	"os"
	"os/signal"
	"runtime/debug"
	"syscall"

	"github.com/andiahmadysp/glossa/internal/cli"
)

// version is set by release builds with -ldflags "-X main.version=...".
var version = ""

func main() {
	if version == "" {
		version = "dev"
		if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
			version = info.Main.Version // set by `go install module@version`
		}
	}
	// SIGHUP too: closing the terminal must also stop the AI tool working for us
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	code := cli.Main(ctx, os.Args[1:], version)
	stop()
	os.Exit(code)
}
