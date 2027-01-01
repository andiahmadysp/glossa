# Security

Report a vulnerability privately through
[GitHub security advisories](https://github.com/andiahmadysp/glossa/security/advisories/new), not in a
public issue. Say what you did, what happened, and which version (`glossa version`).

## What glossa trusts

- **Book files are untrusted.** They are parsed, never executed, and never unpacked to disk. Control
  characters are removed from what is shown or added, so neither a book nor a reply can send escape
  sequences to your terminal.
- **The built book carries the original's files as they are.** When glossa annotates an EPUB, whatever
  that file holds, scripts and remote links included, is still in the copy. Only the added notes are
  escaped. `glossa build --clean` writes a new book from the text alone.
- **Book text goes into a prompt.** A hostile book could try to instruct the model. The Claude and
  Copilot engines are started with their tools switched off, and every engine runs in an empty
  temporary folder, but other tools may still have abilities of their own. Only process files from sources you trust,
  especially with a custom engine.
- **Replies are data.** They are read as JSON and written into the book; nothing in them is run.
- **Updates come from this repository's releases, over HTTPS.** `glossa update` compares the download
  with the checksum file of the same release. That catches a damaged download, not a release made by
  someone who took over the repository.
- glossa stores no credentials.
