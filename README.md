# glossa

**Read hard English books in English, with quiet help in your own language.**

glossa is a terminal app. Give it a book you own (EPUB or TXT) and it makes a copy in which the hard
parts explain themselves: tap a word, a long sentence or a name, and the help appears over the page.
You read the result in Apple Books or another EPUB reader.

![Three popups on pages of Frankenstein: a word, a sentence in plain English, and a name](docs/popups.png)

<sub>Real output for *Frankenstein* with Indonesian help, rendered in a browser. Your reading app
draws popups in its own style.</sub>

## What you get

| Help | On the page | Your choice |
|---|---|---|
| **Hard words**: simple English, then your language | a dotted underline | all, advanced, rare or none; English only or yours only |
| **Hard sentences**: the same thing said plainly | a small ° | on or off |
| **Names**: who this is, without spoilers | a faint line | on or off |
| **Recaps**: what just happened, facts only | at the end of each section | after, before, only when tapped, or off |
| **Word list** and **Anki cards** | optional | per section, at the end, or none |

Your book stays your book: text, cover, pictures, styles and metadata are kept, and glossa only adds
to a copy. No flashcards to keep up with, nothing to type while reading, and no API key: the
language work is done by an AI tool you are already signed in to.

![A page of the built book with a recap in Indonesian at the end of a letter](docs/page.png)

## Quick start

```sh
go install github.com/andiahmadysp/glossa@latest
glossa
```

The first start asks four things: which AI tool you use, the language of the help, which words to
mark, and your first book. Drop a file on the window, type its path, or pick one of the newest in
your Downloads folder when adding from the library. A public domain book from
[Project Gutenberg](https://www.gutenberg.org) is a good first try.

![The setup asking which words to mark, with a sample sentence](docs/setup.png)

Process three sections, read them, then decide about the rest.

## Install

**With Go 1.27 or newer**

```sh
go install github.com/andiahmadysp/glossa@latest
```

**Prebuilt binary (macOS and Linux)**

```sh
curl -fsSL https://raw.githubusercontent.com/andiahmadysp/glossa/main/install.sh | sh
```

It checks the download against the release checksums and installs to `~/.local/bin`. For Windows,
take the zip from the [releases page](https://github.com/andiahmadysp/glossa/releases).

**From source**

```sh
git clone https://github.com/andiahmadysp/glossa && cd glossa && go build .
```

**Update**

```sh
glossa update          # install the newest release in place of this one
glossa update --check  # only look
```

When a newer version is out, glossa says so after a command and in the library, where `u` opens the
update screen. The download is checked against the release checksums. A build from source that is not
a release is left alone. To stop the notice, use `glossa config set update_check off`.

You also need one AI command line tool, installed and signed in:

| Engine | Tool | Status |
|---|---|---|
| `claude` (default) | [Claude Code](https://claude.com/claude-code) | works, shows live progress |
| `antigravity` | Google Antigravity CLI (`agy`) | works (tried on one section) |
| `copilot` | GitHub Copilot CLI | works (tried on one section) |
| `gemini` | Gemini CLI | not verified; personal Google accounts could not sign in when last tried |
| `codex` | OpenAI Codex CLI | not verified |
| `ollama` | local models | works (tried with a very small model); needs a model name, nothing leaves your computer |
| `custom` | any command that reads a prompt on stdin | you decide |

`glossa doctor` checks the setup. `glossa doctor --test` makes one small real call.

## Make it comfortable

Open a book and choose **Reading options**, or use `glossa config set KEY VALUE`. Then build again:
what you switch off disappears from the page, with no new AI calls.

![The reading options screen](docs/reading.png)

| If you want | Set |
|---|---|
| only word help | `names off`, `sentences off`, `recaps off` |
| recaps out of sight until you ask | `recaps tap`: a Recap link opens each on its own page, with a link back |
| a clean page, everything still tappable | `underline none` (or `faint`) |
| to stay in English | `meanings english` |
| fewer marks | `words advanced` or `words rare`, and `repeats first` |
| no word popups at all | `words off` |

Words you already know can be dropped for good with `k` while reviewing, or `glossa known`.

Something that was off while a section was processed may not have been written for it. To add it
later: `glossa gloss BOOK --all` for sentences, `glossa redo --all` then `glossa run` for recaps.
Pronunciation only comes with words marked from then on.

## Using it

Run `glossa` with no arguments. Everything is reachable from the screens; `?` lists the keys and `/`
opens the commands.

![The library: each book with one cell per section](docs/home.png)

While a book is processed you see what each section is doing. Press `esc` and keep browsing; the run
continues. `p` pauses, `s` stops, and finished sections are always saved.

![Three sections being processed at once](docs/run.png)

Read the results before you build. Fix a meaning with `e`, mark a word you already know with `k`, or
redo a whole section with `r`.

![A recap and the marked words of one section](docs/review.png)

### Commands

Everything also works without the screens, which suits scripts.

```sh
glossa add walden.epub --preview   # see how it will be split, writes nothing
glossa add walden.epub             # add it to the library
glossa run walden --limit 3        # process three sections
glossa run walden                  # the rest; Ctrl-C is safe, run again to resume
glossa build walden --open         # write the EPUB and open it
```

| Command | What it does |
|---|---|
| `add FILE` | start a book, or import it again keeping finished work (`--force`) |
| `list`, `status [BOOK]` | progress (`--json` for scripts) |
| `run [BOOK]` | process pending sections (`--limit`, `--wait`, `--plain`, `--engine`, `--model`) |
| `review [BOOK]` | read and correct recaps and words |
| `gloss [BOOK]` | mark words again, recaps untouched |
| `build [BOOK]` | write the EPUB (`--validate` runs epubcheck, `--clean` builds from the text only, `--show` opens its folder) |
| `attach [BOOK] FILE.epub` | keep the original with a book that was added without it |
| `cover [BOOK] FILE` | set the cover from a picture or an EPUB |
| `export [BOOK]` | marked words as Anki cards, each with its sentence |
| `known` | words that should never be marked; `known import FILE` takes a list |
| `check`, `redo ID...` | re-check recaps, or process sections again |
| `next`, `submit` | do a section by hand in any chat window |
| `config` | read and change settings |
| `update` | install the newest release (`--check` only looks) |
| `remove BOOK` | delete a book and everything made for it |
| `doctor`, `install-skill`, `home` | setup check, Claude Code skill, library folder |

`glossa help COMMAND` shows the options. Exit codes: 0 done, 1 failed, 2 wrong usage, 3 stopped at a
usage limit.

## The built book

From an EPUB, glossa keeps a copy of the file in the book folder and writes its notes into a copy of
that copy. Nothing of yours is removed or restyled. Older EPUB 2 files are saved as EPUB 3, which the
popups need; markup that only EPUB 2 allows, such as empty fields, is dropped on the way.

From a TXT file, or with `--clean`, it builds a plain book with one quiet style. Chapter titles are
set as headings, also when the text only writes them as short lines in capitals. A book with no cover
picture gets a simple drawn one. A Project Gutenberg text keeps its title and author, and older files
in UTF-16 or Windows-1252 are read as they are.

### Books from Apple Books

A Mac keeps those as folders that end in `.epub`, and glossa reads them as they are: drag one from
Finder, or copy it to Downloads first. What the app noted about you, such as `iTunesMetadata.plist`,
is left out. Books bought in the Apple store are DRM protected and are refused.

## How a book is split

A section is what one recap covers. glossa takes, in this order:

1. the book's own table of contents, at the level closest to `section_size`
2. chapter headings in the text
3. one chapter per file, when the files open with a title
4. parts of about `section_size` words

Long chapters are cut into numbered parts. `glossa add FILE --preview` shows the result and which of
these was used.

A book added by an older glossa has no stored original. Give it one, and the sections and finished
work stay as they are:

```sh
glossa attach walden ~/Downloads/walden.epub
glossa cover walden walden.jpg     # or only set a cover
```

## Usage limits

Each section is one call to your AI tool, and counts against your plan like any other use of it. A
section of about 3,000 words takes on the order of a minute; three run at once by default.

With Claude Code, glossa shows how much of your limits is used and pauses before you run out
(`stop_at`, 95 percent by default). `glossa run --wait` waits for the reset and continues.

Once a few sections are done, the book screen and `glossa status` also say about how many tokens the
rest will take, going by what those used.

## Settings

Change them on the settings screen (`s` in the library), or with `glossa config set KEY VALUE`.
`glossa config` lists all of them.

| Reading | Default | Values |
|---|---|---|
| `language` | from your system | language of recaps and translations, for books added from now on |
| `meanings` | `both` | popups in `both` languages, `english` or `translation` only |
| `words` | `all` | `all`, `advanced`, `rare`, `off` |
| `underline` | `dotted` | `dotted`, `faint`, `none` |
| `sentences` | on | plain paraphrases |
| `recaps` | `after` | `after`, `before`, `tap`, `off` |
| `names` | on | name popups |
| `word_list` | `off` | `section`, `end` |
| `repeats` | `all` | underline a word every time, or only the `first` time in a section |
| `ipa` | off | pronunciation in word popups |

| Running and books | Default | Meaning |
|---|---|---|
| `engine`, `model`, `effort` | `claude` | which AI tool and how it runs |
| `parallel` | 3 | sections at once; 1 gives each section the full story before it |
| `stop_at` | 95 | pause at this percent of your limit |
| `section_size` | 3000 | preferred words per section |
| `layout` | `original` | annotate the original EPUB, or build a `clean` one from the text |
| `open_after_build` | off | open the EPUB in your reading app |
| `library` | `~/Glossa` | where books are kept |
| `update_check` | on | ask github.com once a day whether a newer version is out |

Environment: `GLOSSA_HOME` (library folder), `GLOSSA_CONFIG` (settings file), `GLOSSA_ENGINE`,
`GLOSSA_ENGINE_CMD` (the custom engine), `NO_COLOR`. `GLOSSA_NO_UPDATE_NOTIFIER`,
`NO_UPDATE_NOTIFIER` or `CI` also stop the update notice.

## Your files

Everything is plain text you can read and edit. One folder per book:

```
~/Glossa/<book>/
  notes.md          names, terms and forms of address; edit it to steer the recaps
  recaps/s001.md    one per section
  glossary.json     the marked words and sentences
  sections.json, state.json, meta.json
  source.epub       a copy of the EPUB you added, and cover.jpg taken from it or chosen by you
  out/<Title>.epub
```

- **Wrong split?** Write `overrides.json` in the book folder and add the book again with `--force`:
  `{"boundaries": [{"anchor": "first words of the section", "label": "Part Two"}]}`
- **Different voice?** Copy a style file from [`internal/prompt/data`](internal/prompt/data) to
  `~/Glossa/style.<language>.md` (all books) or `<book>/style.md` (one book). Two or three passages
  you love under "Reference passages" work better than any instruction. Indonesian has its own
  style guide; other languages share a general one.

## Privacy

- The text of each section is sent to the provider of the AI tool you choose, under their terms.
  With `ollama` it stays on your computer.
- glossa has no server, account or telemetry. It never reads or stores your sign-in: it runs the
  tool you installed, as you.
- Once a day it asks github.com which version is newest. Nothing about you or your books is sent.
  `update_check off` stops it.
- With `claude`, glossa runs the unmodified Claude Code binary with its tools switched off. Your
  plan's terms and limits apply, for your own individual use.

## Limits and honesty

- Recaps and meanings are written by AI and nobody reviews them. Treat them as help, not authority.
- Popups use the EPUB 3 footnote standard and the design targets Apple Books. Built files pass
  epubcheck; other reading apps may show the notes differently.
- An original EPUB with invalid markup stays invalid; `epubcheck` may report its problems. `--clean`
  builds a file that does not depend on it.
- Protected (DRM) files are not supported. Only process books you have the right to use, and do not
  share the built EPUB of a book that is still in copyright.
- macOS and Linux are the main targets. The Windows build is tested automatically, not by hand.

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md). Security reports: [SECURITY.md](SECURITY.md).

glossa is an independent project. It is not affiliated with or endorsed by Anthropic, Google,
GitHub, OpenAI or Apple.

[MIT license](LICENSE). The repository contains no book text; screenshots use public domain works.
