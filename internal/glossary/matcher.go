// Package glossary validates model replies, merges them into a book and finds words in text.
package glossary

import (
	"unicode"

	"github.com/andiahmadysp/glossa/internal/text"
)

type node struct {
	next map[rune]*node
	key  string
	end  bool
}

// Matcher finds the longest known form at each position, whole words only, ignoring case.
type Matcher struct {
	root  node
	empty bool
	exact bool // match case too, for names
}

// NewMatcher builds a matcher from form to key pairs.
func NewMatcher(forms map[string]string) *Matcher { return newMatcher(forms, false) }

// NewExactMatcher is case sensitive, so a person called "Will" does not mark every "will".
func NewExactMatcher(forms map[string]string) *Matcher { return newMatcher(forms, true) }

func newMatcher(forms map[string]string, exact bool) *Matcher {
	m := &Matcher{empty: len(forms) == 0, exact: exact}
	for form, key := range forms {
		n := &m.root
		for _, r := range form {
			r = m.fold(r)
			if n.next == nil {
				n.next = map[rune]*node{}
			}
			c := n.next[r]
			if c == nil {
				c = &node{}
				n.next[r] = c
			}
			n = c
		}
		if n != &m.root {
			n.end, n.key = true, key
		}
	}
	return m
}

func (m *Matcher) fold(r rune) rune {
	if m.exact {
		return r
	}
	return unicode.ToLower(r)
}

// Match is a found form: rune range and the key it belongs to.
type Match struct {
	Start, End int
	Key        string
}

// A form may not be glued to a letter, digit, apostrophe or hyphen before it, nor to a
// letter, digit or hyphen after it ("Tom's" still matches "Tom").
func openBefore(r rune) bool { return !text.IsWordRune(r) && r != '’' && r != '\'' && r != '-' }
func openAfter(r rune) bool  { return !text.IsWordRune(r) && r != '-' }

// Find returns the non overlapping matches in s, left to right.
func (m *Matcher) Find(s []rune) []Match {
	if m.empty {
		return nil
	}
	var out []Match
	for i := 0; i < len(s); i++ {
		if i > 0 && !openBefore(s[i-1]) {
			continue
		}
		n := &m.root
		var best *node
		bestEnd := 0
		for j := i; j < len(s); j++ {
			if n = n.next[m.fold(s[j])]; n == nil {
				break
			}
			if n.end && (j+1 == len(s) || openAfter(s[j+1])) {
				best, bestEnd = n, j+1
			}
		}
		if best != nil {
			out = append(out, Match{i, bestEnd, best.key})
			i = bestEnd - 1
		}
	}
	return out
}
