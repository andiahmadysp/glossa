// Package text holds small helpers: counting, slugs, hashing and safe file writes.
package text

import (
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

// CountWords counts whitespace separated words.
func CountWords(s string) int { return len(strings.Fields(s)) }

// Collapse turns every run of Unicode whitespace into one space and trims.
func Collapse(s string) string { return strings.Join(strings.Fields(s), " ") }

// Slugify makes a folder name from a title.
func Slugify(s, fallback string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			dash = false
			b.WriteRune(r)
		} else {
			dash = true
		}
	}
	out := b.String()
	if len(out) > 60 {
		out = out[:60]
	}
	out = strings.Trim(out, "-")
	if out == "" {
		return fallback
	}
	return out
}

// Clean removes control characters, which a terminal would obey, from text that came from a
// book or a model. Line breaks and tabs stay.
func Clean(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, s)
}

// SHA1Hex returns the hex SHA-1 of s.
func SHA1Hex(s string) string {
	sum := sha1.Sum([]byte(s))
	return hex.EncodeToString(sum[:])
}

// Prefix returns the first n runes of s.
func Prefix(s string, n int) string {
	for i := range s {
		if n == 0 {
			return s[:i]
		}
		n--
	}
	return s
}

// AtomicWrite replaces path through a uniquely named temporary file, so an interrupted
// or concurrent write never leaves half a file.
func AtomicWrite(path string, data []byte) (err error) {
	dir := filepath.Dir(path)
	if err = os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			os.Remove(tmp.Name())
		}
	}()
	if _, err = tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err = tmp.Chmod(0o644); err != nil {
		tmp.Close()
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// EncodeJSON writes v the way the library files are written: one space indent, no HTML escaping.
func EncodeJSON(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", " ")
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// WriteJSON atomically writes v to path.
func WriteJSON(path string, v any) error {
	data, err := EncodeJSON(v)
	if err != nil {
		return err
	}
	return AtomicWrite(path, data)
}

// ReadJSON decodes path into v. A missing file is not an error and leaves v unchanged.
func ReadJSON(path string, v any) error {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, v); err != nil {
		return &os.PathError{Op: "read", Path: path, Err: err}
	}
	return nil
}

// IsWordRune matches what Python's \w matches for text: letters, numbers and the underscore.
func IsWordRune(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsNumber(r) }

// Lower lowercases rune by rune, which keeps rune positions stable.
func Lower(s string) string { return strings.Map(unicode.ToLower, s) }

// ContainsWord reports whether form occurs in lowered as a whole word. Both must be lowercase.
func ContainsWord(lowered, form string) bool {
	if form == "" {
		return false
	}
	from := 0
	for {
		i := strings.Index(lowered[from:], form)
		if i < 0 {
			return false
		}
		start := from + i
		end := start + len(form)
		before, _ := lastRune(lowered[:start])
		after, _ := firstRune(lowered[end:])
		if !IsWordRune(before) && !IsWordRune(after) {
			return true
		}
		from = start + 1
	}
}
