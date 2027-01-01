---
name: glossa
description: Work on a glossa book (annotated EPUB with word help and recaps). Use when the user wants to add a book, continue or resume processing, write or fix recaps, check progress, or build the EPUB. Trigger on "glossa", "lanjut buku", "resume book", "build epub", "recap bab".
---

# glossa

`glossa` keeps all state in files, so any session can pause and resume. It never needs an API key:
an AI command line tool does the language work, either through `glossa run` (headless) or through
you in this session.

## Commands

```
glossa add FILE --preview     show how a file would be split, writing nothing
glossa add FILE               start a book from .epub or .txt (also an Apple Books .epub folder)
glossa status [BOOK] --json   progress and next section
glossa run [BOOK] --limit N   process pending sections; Ctrl-C is safe
glossa next [ID]              print the work packet for a section
glossa submit [ID] --file F   apply a JSON reply (stdin by default)
glossa check                  re-run the cheap recap checks
glossa redo ID...             send sections back to pending
glossa build [--validate]     write out/<Title>.epub (the original's cover and layout stay)
glossa attach BOOK FILE.epub  give an older book its original EPUB
glossa cover BOOK FILE        set the cover from a picture or an EPUB
```

## Rules

1. Run `glossa status` first. Never guess what is done.
2. For a first try use `glossa run --limit 3`, so the reader can judge the recap style before the rest.
3. When working a section by hand: `glossa next`, write the JSON reply exactly as the packet asks
   (one object, no fence), then `glossa submit`. Do not edit `state.json` or `recaps/` directly.
4. Recaps are facts only: no themes, symbols or judgments. Keep names exactly as in `notes.md`.
5. Previewing a split is free. Importing again (`glossa add FILE --force`) keeps the work on unchanged
   sections. If `add` says the file would drop finished work, ask before using `--force`; `--name`
   keeps both. Fix bad splits with `overrides.json` in the book folder
   (`{"boundaries": [{"anchor": "text the section starts with", "label": "..."}]}`), not by editing
   `sections.json`.
6. Do not upload or share book text or recaps anywhere else. Books are the user's own files.
