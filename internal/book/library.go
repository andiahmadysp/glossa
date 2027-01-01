package book

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/andiahmadysp/glossa/internal/text"
)

// Library is the folder that holds all books.
type Library struct{ Home string }

// Books lists the imported books by folder name.
func (l Library) Books() ([]*Book, error) {
	entries, err := os.ReadDir(l.Home)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []*Book
	for _, e := range entries {
		if b := Open(filepath.Join(l.Home, e.Name())); e.IsDir() && b.Exists() {
			out = append(out, b)
		}
	}
	return out, nil
}

// Summaries reads every book. A damaged book is skipped and reported.
func (l Library) Summaries() ([]Summary, []error) {
	books, err := l.Books()
	if err != nil {
		return nil, []error{err}
	}
	var out []Summary
	var errs []error
	for _, b := range books {
		s, err := b.Summary()
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", b.Folder(), err))
			continue
		}
		out = append(out, s)
	}
	return out, errs
}

// Find resolves a book: a path, a name or unique prefix in the library, the book the
// current folder is inside, or the only book there is.
func (l Library) Find(arg, cwd string) (*Book, error) {
	books, err := l.Books()
	if err != nil {
		return nil, err
	}
	if arg != "" {
		for _, cand := range []string{arg, filepath.Join(l.Home, arg)} {
			if b := Open(cand); b.Exists() {
				abs, err := filepath.Abs(cand)
				if err != nil {
					return nil, err
				}
				return Open(abs), nil
			}
		}
		var hits []*Book
		for _, b := range books {
			if strings.HasPrefix(b.Folder(), arg) {
				hits = append(hits, b)
			}
		}
		switch len(hits) {
		case 1:
			return hits[0], nil
		case 0:
			return nil, fmt.Errorf("no book named %q. See: glossa list", arg)
		}
		return nil, fmt.Errorf("%q fits several books: %s", arg, folders(hits))
	}
	if abs, err := filepath.Abs(cwd); err == nil {
		for dir := abs; ; dir = filepath.Dir(dir) {
			if b := Open(dir); b.Exists() {
				return b, nil
			}
			if filepath.Dir(dir) == dir {
				break
			}
		}
	}
	switch len(books) {
	case 1:
		return books[0], nil
	case 0:
		return nil, errors.New("no books yet. Start one with: glossa add <file.epub>")
	}
	return nil, fmt.Errorf("several books, name one: %s", folders(books))
}

func (l Library) knownPath() string { return filepath.Join(l.Home, "known.txt") }

// Known returns the words the reader already knows, lowercased.
func (l Library) Known() map[string]bool {
	m := map[string]bool{}
	data, err := os.ReadFile(l.knownPath())
	if err != nil {
		return m
	}
	for _, line := range strings.Split(string(data), "\n") {
		if w := strings.ToLower(strings.TrimSpace(line)); w != "" && !strings.HasPrefix(w, "#") {
			m[w] = true
		}
	}
	return m
}

// SetKnown adds or removes words and returns how many changed.
func (l Library) SetKnown(known bool, words ...string) (int, error) {
	m := l.Known()
	changed := 0
	for _, w := range strings.Split(strings.Join(words, ","), ",") { // a word or phrase never has one
		w = strings.ToLower(strings.TrimSpace(w))
		if w == "" || m[w] == known {
			continue
		}
		if known {
			m[w] = true
		} else {
			delete(m, w)
		}
		changed++
	}
	if changed == 0 {
		return 0, nil
	}
	list := make([]string, 0, len(m))
	for w := range m {
		list = append(list, w)
	}
	slices.Sort(list)
	data := "# Words glossa should not mark. One per line.\n" + strings.Join(list, "\n") + "\n"
	return changed, text.AtomicWrite(l.knownPath(), []byte(data))
}

// Lock stops two processes from working on one book. Call the returned function to release it.
func (b *Book) Lock() (func(), error) {
	p := b.path(".lock")
	for attempt := 0; attempt < 2; attempt++ {
		f, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err == nil {
			fmt.Fprint(f, os.Getpid())
			f.Close()
			return func() { os.Remove(p) }, nil
		}
		if !errors.Is(err, fs.ErrExist) {
			return nil, err
		}
		data, _ := os.ReadFile(p)
		pid, _ := strconv.Atoi(strings.TrimSpace(string(data)))
		if pid > 0 && processAlive(pid) {
			return nil, fmt.Errorf("another glossa process (%d) is working on this book", pid)
		}
		os.Remove(p) // left behind by a process that ended
	}
	return nil, errors.New("could not lock the book")
}

func folders(books []*Book) string {
	names := make([]string, len(books))
	for i, b := range books {
		names[i] = b.Folder()
	}
	return strings.Join(names, ", ")
}
