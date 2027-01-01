# Changelog

## 0.1.3

- Enter on a finished book builds it. Adding the original EPUB was the first choice on books from an
  older glossa; it is now called "Use the original EPUB" and sits lower in the list.
- Building and exporting end on their own screen, with the file's place and buttons to open it or
  show its folder. `build --show` does the latter.
- Building no longer asks for the original EPUB every time.
- Clean layout: the parts of a long chapter read as one chapter, with one heading and one entry in
  the contents, and chapter titles written as lines in capitals are set as headings.
- A WebP cover is turned into a JPEG, which reading apps show.
- Importing an EPUB whose words are note links, as annotated editions have, no longer drops the words.
- Messages are easier to see, and the command list offers "Watch the run" only when there is one.

## 0.1.2

- A Project Gutenberg TXT keeps its title and author, and old Windows-1252 and UTF-16 files are read
  instead of coming out as broken letters.
- Adding a different file under a title already in the library asks before finished work is dropped.
- A settings file that cannot be read is no longer overwritten with the defaults. `config reset`
  still replaces it.
- Name notes: ordinary titles such as "master" are no longer taken as names, a name mentioned inside
  another note is not lost, and a short name you add by hand no longer matches inside a longer word.
- A word right after an opening single quote is marked.
- The About page no longer promises recaps a book does not have.
- Setup starts on a tool that is installed, keeps your own command, and stays skipped once skipped.
- `doctor` checks the engine named in `GLOSSA_ENGINE`.
- `check`, `export`, `help` and a short book name that fits several books say what is wrong instead
  of reporting success or finding nothing.
- Smaller fixes: `file://` paths with encoded letters, known words typed with commas, the warning
  about missing recaps, and the update notice right after it was turned off.

## 0.1.1

- A recap kept for a tap (`recaps tap`) now opens on a page of its own with a link back, instead of
  a popup that some reading apps cannot scroll.
- `glossa update` installs the newest release after checking it against the published checksum, and
  `--check` only looks. In the screens, `u` does the same.
- glossa says when a newer version is out. It asks github.com once a day, and `update_check off`
  stops that.
- The Ollama engine has been tried with a small local model.
- Replaces 0.1.0.

## 0.1.0

First public release.

- Interactive screens with a first run setup, a library, live progress per section, a review screen
  to correct results, and settings.
- Commands for everything the screens do, with `--json` output for scripts.
- EPUB and TXT import. Chapters come from the book's table of contents, then its headings, then its
  files. The unpacked `.epub` folders of Apple Books on a Mac can be added as they are.
- Word meanings, sentence paraphrases, spoiler free name notes and recaps, written into a copy of
  the original EPUB, so its cover, pictures, styles and metadata stay. TXT books get a clean layout
  with a drawn cover.
- Reading options: choose what the page shows (word marks and their underlines, popup language,
  paraphrases, names, recaps after, before or only when tapped) and build again without new AI calls.
- `attach` and `cover` for books added without their original file.
- Anki export and a list of words you already know.
- Engines: Claude Code, Antigravity and Copilot CLI; Gemini, Codex, Ollama and custom commands
  (not verified).
- Parallel processing that resumes after any interruption and pauses before a usage limit.
