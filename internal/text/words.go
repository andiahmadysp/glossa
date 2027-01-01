package text

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

func firstRune(s string) (rune, int) {
	if s == "" {
		return 0, 0
	}
	return utf8.DecodeRuneInString(s)
}

func lastRune(s string) (rune, int) {
	if s == "" {
		return 0, 0
	}
	return utf8.DecodeLastRuneInString(s)
}

func set(words string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(words) {
		m[w] = true
	}
	return m
}

var functionWords = set(`a an the of to in on at by for from with without within into onto upon over under about above
across after against along among around as before behind below beneath beside besides between beyond but down during
except inside like near off out outside past since than through throughout till toward towards until up via and or
nor so yet if then that this these those his her hers him she he it its they them their theirs we us our you your i
my me is are was were be been being am do does did have has had not no who whom whose which what when where while
how why there here some any each every all both either neither one`)

var particles = set("out off up down over away in on through by about around")

var commonPhrases = func() map[string]bool {
	const list = `give up|give in|give back|give away|take on|take off|take up|take out|take over|take care|take place
take part|take back|put on|put up with|put up|put off|put down|put out|get up|get out|get in|get on|get off|get back|get away
get over|get along|go on|go out|go back|go away|go off|go up|go down|go over|come on|come back|come out|come in
come up|come down|come over|look at|look for|look after|look up|look out|look back|look down|turn on|turn off
turn up|turn down|turn out|turn back|turn around|set up|set off|set out|set down|make up|make out|make sure
pick up|pick out|find out|figure out|carry on|carry out|call on|call off|call up|call out|bring up|bring out
bring back|bring about|hold on|hold up|hold out|keep up|keep on|keep out|keep back|run out|run away|run into
run over|show up|show off|sit down|stand up|stand by|stand out|wake up|work out|break down|break out|break up
cut off|cut down|cut out|fall down|fall in|fall out|fall back|hand over|hang on|lay down|let go|let down|let out
pass by|pass on|pay for|pay back|point out|throw away|throw out|think of|think about|talk about|wait for
sooner or later|at least|at last|at once|in fact|of course|as well|as if|as though|in case|in order to|so far
a lot of|a few|a little|kind of|sort of|one another|each other|all right|no longer|any more|by the way
in front of|in spite of|because of|instead of|out of|according to|as for|next to|due to`
	m := map[string]bool{}
	for _, p := range strings.Split(strings.ReplaceAll(list, "\n", "|"), "|") {
		m[p] = true
	}
	return m
}()

var punctuated = regexp.MustCompile(`[.,;:!?"“”()\[\]]`)

// GlossWorthy rejects entries that are not real vocabulary: ordinary phrases such as
// "for her relations", keys with stray punctuation, or phrases that start or end with a function word.
func GlossWorthy(key string, forms []string) bool {
	for _, t := range append([]string{key}, forms...) {
		t = strings.TrimSpace(t)
		if t == "" || punctuated.MatchString(t) {
			return false
		}
		toks := strings.Fields(strings.ToLower(t))
		if len(toks) == 0 || commonPhrases[strings.Join(toks, " ")] || len(toks) > 3 {
			return false
		}
		if len(toks) == 1 {
			if functionWords[toks[0]] {
				return false
			}
			continue
		}
		first := toks[0]
		last := toks[len(toks)-1]
		firstOK := !functionWords[first] || first == "out" || first == "off" || first == "up" ||
			first == "down" || first == "over" || first == "away"
		lastOK := !functionWords[last] || particles[last]
		if !firstOK || !lastOK {
			return false
		}
	}
	return true
}

var (
	bracketed = regexp.MustCompile(`\s*[\(\[][^)\]]*[\)\]]`)
	titleSep  = regexp.MustCompile(`\s+[-–—]\s+|:\s+`)
	noise     = regexp.MustCompile(`(?i)\b(centaur|classics?|editions?|penguin|oxford|everyman'?s?|vintage|modern library|signet|dover|illustrated|annotated|unabridged|complete|new translation|translated|z-?lib\w*|1lib|libgen|epub|mobi|ebook|kindle|gutenberg|wordsworth|barnes|noble|library|press|publishing|books?|collection)\b`)
)

// CleanTitle drops bracketed noise and trailing publisher or series segments.
func CleanTitle(raw string) string {
	const trim = " -–—:,_."
	t := bracketed.ReplaceAllString(raw, "")
	t = strings.Trim(Collapse(t), trim)
	var parts []string // text, separator, text, separator, text
	last := 0
	for _, m := range titleSep.FindAllStringIndex(t, -1) {
		parts = append(parts, t[last:m[0]], t[m[0]:m[1]])
		last = m[1]
	}
	parts = append(parts, t[last:])
	for len(parts) > 2 {
		tail := parts[len(parts)-1]
		if !noise.MatchString(tail) || len(strings.Fields(tail)) > 4 {
			break
		}
		parts = parts[:len(parts)-2]
	}
	t = strings.Trim(strings.Join(parts, ""), trim)
	if t == "" {
		return strings.TrimSpace(raw)
	}
	return t
}
