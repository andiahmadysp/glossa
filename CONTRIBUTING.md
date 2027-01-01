# Contributing

Bug reports and small, focused changes are welcome. For a new feature, open an issue first so we can
agree on it before you spend time.

## Build and test

```sh
go build .
go vet ./...
go test ./...
gofmt -l .          # must print nothing
```

Go 1.27 or newer. Tests are offline: they use made up books and a stand-in engine, and never call an
AI provider. To try the screens without one, run with `GLOSSA_ENGINE=demo` and a throwaway library:

```sh
GLOSSA_HOME=/tmp/glossa-try GLOSSA_CONFIG=/tmp/glossa-try/config.json GLOSSA_ENGINE=demo go run .
```

## Layout

| Path | Job |
|---|---|
| `internal/importer` | read EPUB and TXT |
| `internal/sections` | split a book into sections |
| `internal/book` | the files of a book and the library |
| `internal/prompt` | what the AI is asked |
| `internal/engine` | run an AI command line tool and follow its progress |
| `internal/glossary` | check a reply and write it into the book |
| `internal/run` | process sections in parallel, retry, stop at limits |
| `internal/epub` | annotate the original EPUB, or build a clean one |
| `internal/app` | what the screens and the commands share |
| `internal/tui`, `internal/cli` | the two front ends |

## Guidelines

- The screens stay calm: one accent colour, no boxes, words instead of symbols, and every key shown
  on the screen that uses it.
- Anything that can be done on a screen has a command, and the reverse.
- Do not add book text to the repository, in tests or screenshots, unless it is in the public domain.
- A new engine needs a real run before the README calls it working.
- Commits look like `type(scope): summary`, one change each.

## Releasing

Push a tag such as `v0.2.0`. The release workflow builds the binaries and opens a draft release;
check it and publish it by hand.
