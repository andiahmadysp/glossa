package importer

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// Apple Books on a Mac keeps a book unpacked, as a folder with the name of an EPUB.

const (
	maxFolder      = 500 << 20 // total size of an unpacked EPUB
	maxFolderFiles = 20000
	mimetype       = "application/epub+zip"
)

// IsFolder reports whether dir is an unpacked EPUB.
func IsFolder(dir string) bool {
	info, err := os.Stat(filepath.Join(dir, "META-INF", "container.xml"))
	return err == nil && info.Mode().IsRegular()
}

// private are the files a reading app or the system adds to a book folder. Some of them name
// the owner of the book, so they never leave the folder.
func private(name string) bool {
	switch base := path.Base(name); {
	case base == ".DS_Store" || base == "Thumbs.db" || base == "iTunesArtwork":
		return true
	case strings.HasPrefix(base, "iTunesMetadata") && strings.HasSuffix(base, ".plist"):
		return true
	}
	return name == "META-INF/calibre_bookmarks.txt"
}

// Pack writes an unpacked EPUB as one file. Links are not followed, so nothing outside the
// folder gets in.
func Pack(dir string) ([]byte, error) {
	var out bytes.Buffer
	w := zip.NewWriter(&out)
	// readers expect the type first and uncompressed
	m, err := w.CreateHeader(&zip.FileHeader{Name: "mimetype", Method: zip.Store})
	if err != nil {
		return nil, err
	}
	if _, err := io.WriteString(m, mimetype); err != nil {
		return nil, err
	}
	total, count := int64(0), 0
	// the folder itself may be a link, as in some synced folders
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return nil, err
	}
	err = filepath.WalkDir(root, func(file string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && d.Name() == "__MACOSX" {
			return filepath.SkipDir
		}
		if !d.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(root, file)
		if err != nil {
			return err
		}
		name := filepath.ToSlash(rel)
		if strings.HasSuffix(name, ".icloud") {
			return fmt.Errorf("%s is still in iCloud. Open the book once to download it", filepath.Base(dir))
		}
		if name == "mimetype" || private(name) {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if total, count = total+info.Size(), count+1; total > maxFolder || count > maxFolderFiles {
			return fmt.Errorf("%s is too large to be a book", filepath.Base(dir))
		}
		entry, err := w.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate})
		if err != nil {
			return err
		}
		f, err := os.Open(file)
		if err != nil {
			return err
		}
		defer f.Close()
		_, err = io.Copy(entry, f)
		return err
	})
	if err != nil {
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// FileBytes returns the file at path, packing it first when it is an unpacked EPUB.
func FileBytes(file string) ([]byte, error) {
	if IsFolder(file) {
		return Pack(file)
	}
	return os.ReadFile(file)
}
