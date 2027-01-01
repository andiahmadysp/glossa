package epub

import (
	"strings"
	"testing"
)

// The upgrade to EPUB 3 may only change markup. A book about HTML writes such words as text.
func TestModernizeKeepsTheText(t *testing.T) {
	page := `<!DOCTYPE html PUBLIC "-//W3C//DTD XHTML 1.1//EN" "http://www.w3.org/TR/xhtml11/DTD/xhtml11.dtd">` +
		`<html><head><meta http-equiv="Content-Style-Type" content="text/css"/></head><body>` +
		`<table class="a" summary="layout" border="0"><tr><td><img src="i.png" border='0'/></td></tr></table>` +
		`<p>Set summary="totals" on the table.</p><pre> summary='x'</pre></body></html>`
	got := modernize(page)
	for _, want := range []string{`<table class="a">`, `<img src="i.png"/>`, `Set summary="totals" on the table.`, `<pre> summary='x'</pre>`, `<!DOCTYPE html>`} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in %s", want, got)
		}
	}
	if strings.Contains(got, "Content-Style-Type") {
		t.Errorf("obsolete meta kept: %s", got)
	}
}

// Pages saved by Word carry attributes that stop the EPUB 3 checker.
func TestModernizeDropsWordAttributes(t *testing.T) {
	page := `<html xmlns="http://www.w3.org/1999/xhtml" xmlns:v="urn:schemas-microsoft-com:vml"><body>` +
		`<p><img src="a.png" v:shapes="_x0000_i1025"/> Type v:shapes="x" as it is.</p></body></html>`
	got := modernize(page)
	for _, want := range []string{`<img src="a.png"/>`, `Type v:shapes="x" as it is.`, `xmlns:v="urn:schemas-microsoft-com:vml"`} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in %s", want, got)
		}
	}
}
