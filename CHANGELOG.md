# Changelog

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
