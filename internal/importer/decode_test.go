package importer

import (
	"strings"
	"testing"
	"unicode/utf16"
)

// A page read as UTF-16 is written back as UTF-8, so its declaration has to say so.
func TestDecodeRenamesTheEncoding(t *testing.T) {
	for _, declared := range []string{`encoding="UTF-16"`, `encoding="utf-16"`, `encoding='Utf-16'`} {
		page := `<?xml version="1.0" ` + declared + `?><p>é</p>`
		data := []byte{0xff, 0xfe}
		for _, u := range utf16.Encode([]rune(page)) {
			data = append(data, byte(u), byte(u>>8))
		}
		got := Decode(data)
		if !strings.Contains(got, `encoding="UTF-8"`) || !strings.Contains(got, "<p>é</p>") {
			t.Errorf("%s: %s", declared, got)
		}
	}
}
