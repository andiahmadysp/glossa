package glossary

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode"

	"github.com/andiahmadysp/glossa/internal/book"
	"github.com/andiahmadysp/glossa/internal/prompt"
	"github.com/andiahmadysp/glossa/internal/text"
)

// Reply is what a model returns for a section.
type Reply struct {
	Recap     string
	Gist      string
	Words     []book.Word
	Sentences []book.Sentence
	Names     []book.Name
}

var fence = regexp.MustCompile("^```(?:json)?\\s*|\\s*```$")

// Parse reads the JSON object out of a reply, tolerating fences and stray prose. One bad entry
// in a list is dropped, not the whole reply.
func Parse(s string, needRecap bool) (Reply, error) {
	var r Reply
	s = fence.ReplaceAllString(strings.TrimSpace(s), "")
	a, b := strings.Index(s, "{"), strings.LastIndex(s, "}")
	if a < 0 || b <= a {
		return r, errors.New("no JSON object in reply")
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal([]byte(s[a:b+1]), &obj); err != nil {
		return r, fmt.Errorf("reply is not valid JSON: %w", err)
	}
	str := func(key string) string {
		var v string
		_ = json.Unmarshal(obj[key], &v)
		return clean(v)
	}
	items := func(key string, add func(json.RawMessage)) {
		var raw []json.RawMessage
		if json.Unmarshal(obj[key], &raw) == nil {
			for _, item := range raw {
				add(item)
			}
		}
	}
	r.Recap, r.Gist = str("recap"), str("gist")
	if needRecap && r.Recap == "" {
		return r, errors.New("reply has no 'recap'")
	}
	if _, ok := obj["words"]; !needRecap && !ok {
		return r, errors.New("reply has no 'words'")
	}
	items("words", func(raw json.RawMessage) {
		var w book.Word
		if json.Unmarshal(raw, &w) == nil {
			w.Key, w.Pos, w.En, w.Tr, w.IPA = clean(w.Key), clean(w.Pos), clean(w.En), clean(w.Tr), clean(w.IPA)
			for i := range w.Forms {
				w.Forms[i] = clean(w.Forms[i])
			}
			r.Words = append(r.Words, w)
		}
	})
	items("sentences", func(raw json.RawMessage) {
		var v book.Sentence
		if json.Unmarshal(raw, &v) == nil {
			v.Quote, v.Plain, v.Tr = clean(v.Quote), clean(v.Plain), clean(v.Tr)
			r.Sentences = append(r.Sentences, v)
		}
	})
	items("names", func(raw json.RawMessage) {
		var v book.Name
		if json.Unmarshal(raw, &v) == nil {
			v.Name, v.Note = clean(v.Name), clean(v.Note)
			r.Names = append(r.Names, v)
		}
	})
	return r, nil
}

// clean is applied to every string of a reply: it ends up on screen and in files.
func clean(s string) string { return strings.TrimSpace(text.Clean(s)) }

// flatten makes quotation marks and whitespace comparable and remembers where each rune came from.
func flatten(s string) ([]rune, []int) {
	var out []rune
	var at []int
	space := false
	i := 0
	for _, r := range s {
		switch {
		case unicode.IsSpace(r):
			space = len(out) > 0
		default:
			if space {
				out, at = append(out, ' '), append(at, i-1)
				space = false
			}
			switch r {
			case '’', '‘', 'ʼ':
				r = '\''
			case '“', '”', '„':
				r = '"'
			}
			out, at = append(out, r), append(at, i)
		}
		i++
	}
	return out, at
}

// FindQuote returns the rune range of quote in s, allowing for straight versus curly quotation
// marks and different whitespace.
func FindQuote(s, quote string) (int, int, bool) {
	hay, at := flatten(s)
	needle, _ := flatten(quote)
	if len(needle) == 0 {
		return 0, 0, false
	}
	i := strings.Index(string(hay), string(needle))
	if i < 0 {
		return 0, 0, false
	}
	start := len([]rune(string(hay)[:i]))
	return at[start], at[start+len(needle)-1] + 1, true
}

// Added counts what a reply contributed.
type Added struct{ Words, Sentences, Names int }

// Merge adds new words and sentence notes. Existing entries are never changed. A word none of
// whose forms occur in the section is dropped: the model made it up or mistyped it.
func Merge(g *book.Glossary, sec book.Section, r Reply, translate bool) Added {
	var added Added
	have := map[string]bool{}
	for _, w := range g.Words {
		have[strings.ToLower(w.Key)] = true
	}
	body := sec.Text()
	lowered := text.Lower(body)
	for _, w := range r.Words {
		w.Key, w.Pos, w.En, w.Tr = strings.TrimSpace(w.Key), strings.TrimSpace(w.Pos), strings.TrimSpace(w.En), strings.TrimSpace(w.Tr)
		if w.Key == "" || w.Pos == "" || w.En == "" || (translate && w.Tr == "") || len(w.Forms) == 0 {
			continue
		}
		var forms []string
		for _, f := range w.Forms {
			if strings.TrimSpace(f) != "" {
				forms = append(forms, f)
			}
		}
		if !text.GlossWorthy(w.Key, w.Forms) || have[strings.ToLower(w.Key)] {
			continue
		}
		hasKey, present := false, false
		for _, f := range forms {
			hasKey = hasKey || f == w.Key
		}
		if !hasKey {
			forms = append([]string{w.Key}, forms...)
		}
		for _, f := range forms {
			present = present || text.ContainsWord(lowered, text.Lower(f))
		}
		if !present {
			continue
		}
		if w.Level < 1 || w.Level > 3 {
			w.Level = 0
		}
		w.Forms = forms
		g.Words = append(g.Words, w)
		have[strings.ToLower(w.Key)] = true
		added.Words++
	}
	quoted := map[string]bool{}
	for _, s := range g.Sentences {
		quoted[s.Quote] = true
	}
	runes := []rune(body)
	for _, s := range r.Sentences {
		start, end, ok := FindQuote(body, s.Quote)
		if !ok || strings.TrimSpace(s.Plain) == "" {
			continue
		}
		quote := string(runes[start:end])
		if quoted[quote] {
			continue
		}
		g.Sentences = append(g.Sentences, book.Sentence{Section: sec.ID, Quote: quote,
			Plain: strings.TrimSpace(s.Plain), Tr: strings.TrimSpace(s.Tr)})
		quoted[quote] = true
		added.Sentences++
	}
	return added
}

var (
	englishStop  = map[string]bool{"the": true, "and": true, "of": true, "to": true, "was": true, "with": true, "that": true, "his": true, "her": true, "were": true, "they": true, "which": true, "had": true}
	englishToken = regexp.MustCompile(`[a-z']+`)
	interpretive = []string{"melambangkan", "simbol", "pesan moral", "menunjukkan bahwa", "mencerminkan", "ironi", "ironis",
		"metafora", "alegori", "tema ", "menyiratkan", "menggambarkan bahwa", "sejatinya"}
	calques = []struct {
		name string
		re   *regexp.Regexp
	}{
		{"yang mana", regexp.MustCompile(`\byang mana\b`)},
		{"dimana", regexp.MustCompile(`\bdimana\b`)},
		{"adalah merupakan", regexp.MustCompile(`\badalah merupakan\b`)},
		{"merupakan", regexp.MustCompile(`\bmerupakan\b`)},
	}
)

// Issue is a finding about a recap. An error flags the section.
type Issue struct {
	Error   bool
	Message string
}

func (i Issue) String() string {
	if i.Error {
		return "error: " + i.Message
	}
	return "warn: " + i.Message
}

// Check runs the cheap tests on a recap. No model needed.
func Check(recap string, sourceWords int, lang string) []Issue {
	var issues []Issue
	n := text.CountWords(recap)
	target := prompt.RecapTarget(sourceWords)
	if n == 0 {
		return []Issue{{true, "empty recap"}}
	}
	if float64(n) < max(40, float64(target)*0.5) {
		issues = append(issues, Issue{true, fmt.Sprintf("too short (%d words, target about %d)", n, target)})
	}
	if float64(n) > float64(target)*1.8 {
		issues = append(issues, Issue{true, fmt.Sprintf("too long (%d words, target about %d)", n, target)})
	}
	last := []rune(strings.TrimRightFunc(recap, unicode.IsSpace))
	if len(last) > 0 && !strings.ContainsRune(".!?”\"…)。！？؟।", last[len(last)-1]) {
		issues = append(issues, Issue{false, "does not end with sentence punctuation (cut off?)"})
	}
	if strings.Contains(recap, "\n#") || strings.Contains(recap, "**") ||
		strings.ContainsAny(text.Prefix(strings.TrimLeftFunc(recap, unicode.IsSpace), 1), "#-*") {
		issues = append(issues, Issue{false, "contains markdown"})
	}
	low := strings.ToLower(recap)
	if lang != "en" {
		leak := 0
		for _, t := range englishToken.FindAllString(low, -1) {
			if englishStop[t] {
				leak++
			}
		}
		if leak >= 4 {
			issues = append(issues, Issue{true, fmt.Sprintf("looks untranslated: %d common English words", leak)})
		}
	}
	if lang == "id" {
		var hits []string
		for _, w := range interpretive {
			if strings.Contains(low, w) {
				hits = append(hits, strings.TrimSpace(w))
			}
		}
		if len(hits) > 0 {
			issues = append(issues, Issue{false, "interpretive wording: " + strings.Join(hits, ", ")})
		}
		var found []string
		for _, c := range calques {
			if c.re.MatchString(low) {
				found = append(found, c.name)
			}
		}
		if len(found) > 0 {
			issues = append(issues, Issue{false, "possible calque: " + strings.Join(found, ", ")})
		}
	}
	return issues
}

// Failed reports whether any issue flags the section.
func Failed(issues []Issue) bool {
	for _, i := range issues {
		if i.Error {
			return true
		}
	}
	return false
}
