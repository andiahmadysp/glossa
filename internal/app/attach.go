package app

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/andiahmadysp/glossa/internal/book"
	"github.com/andiahmadysp/glossa/internal/epub"
	"github.com/andiahmadysp/glossa/internal/importer"
)

// NeedsSource reports whether the book came from an EPUB that is not kept with it, so a build
// cannot have its cover and layout.
func NeedsSource(b *book.Book, m book.Meta) bool { return !b.HasSource() && isEPUB(m.Source) }

// Attached says what Attach found in the file.
type Attached struct {
	Found, Total int // paragraphs of the book
	Cover        bool
}

// Attach gives a book its source EPUB after the fact, for books added by an older glossa. The
// sections and the finished work are not touched, so the text must be the same.
func (a App) Attach(b *book.Book, file string) (Attached, error) {
	var out Attached
	path, err := given(file)
	if err != nil {
		return out, err
	}
	if !isEPUB(path) {
		return out, errors.New("attach needs the .epub file the book was made from")
	}
	unlock, err := b.Lock()
	if err != nil {
		return out, err
	}
	defer unlock()
	meta, err := b.Meta()
	if err != nil {
		return out, err
	}
	sections, err := b.Sections()
	if err != nil {
		return out, err
	}
	data, _, err := importer.Locate(path)
	if err != nil {
		return out, err
	}
	out.Found, out.Total = epub.Match(sections, data.Blocks)
	if out.Total == 0 || out.Found*10 < out.Total*9 {
		return out, fmt.Errorf("this file does not hold the same text: %d of %d paragraphs found. Use the edition the book was added from",
			out.Found, out.Total)
	}
	if err := b.SaveSource(path); err != nil {
		return out, err
	}
	if !meta.CoverSet {
		if err := b.SaveCover(data.Cover, data.CoverExt); err != nil {
			return out, err
		}
	}
	chosen, _ := b.Cover()
	out.Cover = len(chosen) > 0
	meta.Source, meta.Info = path, &data.Info
	if strings.TrimSpace(meta.Author) == "" {
		meta.Author = data.Author
	}
	return out, b.SaveMeta(meta)
}

// given is the path of a file the reader typed or dropped, which must be there.
func given(file string) (string, error) {
	path, err := filepath.Abs(CleanPath(file))
	if err != nil {
		return "", err
	}
	if info, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("no file at %s", path)
	} else if err != nil {
		return "", err
	} else if info.IsDir() && !(isEPUB(path) && importer.IsFolder(path)) {
		return "", fmt.Errorf("%s is a folder, not a file", path)
	}
	return path, nil
}

const maxCover = 20 << 20

var coverTypes = map[string]string{"image/jpeg": "jpg", "image/png": "png", "image/gif": "gif", "image/webp": "webp"}

// SetCover gives a book a cover from a picture, or from the cover of any EPUB. The type is read
// from the content, not the name.
func (a App) SetCover(b *book.Book, file string) error {
	path, err := given(file)
	if err != nil {
		return err
	}
	unlock, err := b.Lock()
	if err != nil {
		return err
	}
	defer unlock()
	if isEPUB(path) {
		data, err := importer.Load(path, importer.Overrides{})
		if err != nil {
			return err
		}
		if len(data.Cover) == 0 {
			return errors.New("that EPUB has no cover")
		}
		return chooseCover(b, data.Cover, data.CoverExt)
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxCover+1))
	if err != nil {
		return err
	}
	if len(data) > maxCover {
		return fmt.Errorf("that picture is larger than %d MB", maxCover>>20)
	}
	ext := coverTypes[http.DetectContentType(data)]
	if ext == "" {
		return errors.New("a cover needs a JPG, PNG, GIF or WebP picture, or an EPUB")
	}
	return chooseCover(b, data, ext)
}

func chooseCover(b *book.Book, data []byte, ext string) error {
	meta, err := b.Meta()
	if err != nil {
		return err
	}
	if err := b.SaveCover(data, ext); err != nil {
		return err
	}
	meta.CoverSet = true
	return b.SaveMeta(meta)
}
