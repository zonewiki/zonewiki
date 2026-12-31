// A text's words: folded, stemmed and made the index's tokens, and the
// words of a query that rank.

package textsearch

import (
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

// ---- Characters ----

// WordRune: a letter or a number, any script (a word's character, not _).
func WordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) }

func casefold(s string) string { return cases.Fold().String(s) }

// Squash: folded text with runs of whitespace as one space (phrase checks).
func Squash(text string) string { return strings.Join(strings.Fields(fold(text)), " ") }

func RuneLen(s string) int { return len([]rune(s)) }

func sliceRunes(r []rune, a, b int) string { return string(r[a:b]) }

// span is a word's place in a text, in runes.
type span struct{ start, end int }

// words: the runs of letters and digits in text, with their rune spans.
func words(text string) ([]string, []span) {
	var out []string
	var spans []span
	start, i := -1, 0
	var b strings.Builder
	for _, r := range text {
		if WordRune(r) {
			if start < 0 {
				start = i
				b.Reset()
			}
			b.WriteRune(r)
		} else if start >= 0 {
			out, spans = append(out, b.String()), append(spans, span{start, i})
			start = -1
		}
		i++
	}
	if start >= 0 {
		out, spans = append(out, b.String()), append(spans, span{start, i})
	}
	return out, spans
}

// fold: case and accents off ("Müller", "MÜLLER", "muller" match; ß → ss).
func fold(text string) string {
	var b strings.Builder
	for _, r := range norm.NFKD.String(casefold(text)) {
		if norm.NFKD.PropertiesString(string(r)).CCC() == 0 {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// stem: the conservative suffix stripper of search.stem (run/runs/running).
//
//zone:complex 17
func stem(word string) string {
	w := []rune(word)
	if len(w) <= 3 {
		return word
	}
	for _, suf := range []string{"ing", "ed"} {
		if strings.HasSuffix(word, suf) && len(w)-len(suf) >= 3 {
			base := w[:len(w)-len(suf)]
			if suf == "ed" && base[len(base)-1] == 'e' {
				break
			}
			if !strings.ContainsAny(string(base), "aeiouy") {
				break
			}
			if len(base) >= 4 && base[len(base)-1] == base[len(base)-2] && !strings.ContainsRune("aeioulsz", base[len(base)-1]) {
				base = base[:len(base)-1]
			}
			return string(base)
		}
	}
	switch {
	case strings.HasSuffix(word, "sses"):
		return string(w[:len(w)-2])
	case strings.HasSuffix(word, "ies") && len(w) > 4:
		return string(w[:len(w)-3]) + "y"
	case strings.HasSuffix(word, "ss"):
		return word
	case strings.HasSuffix(word, "s") && len(w) > 3:
		return string(w[:len(w)-1])
	}
	return word
}

var (
	linkTargetRE = regexp.MustCompile(`\]\((?:[^()\s]|\([^()\s]*\))*(?:\s+"[^"]*")?\)`)
	linkDefRE    = regexp.MustCompile(`(?m)^( {0,3}\[[^\]]+\]:)\s+\S+.*$`)
)

// StripLinkTargets: markdown with link and image targets off, link text kept.
func StripLinkTargets(text string) string {
	return linkDefRE.ReplaceAllString(linkTargetRE.ReplaceAllString(text, "]"), "$1")
}

// Tokenize: folded, split into words, stemmed.
func Tokenize(text string) []string {
	ws, _ := words(fold(text))
	for i, w := range ws {
		ws[i] = stem(w)
	}
	return ws
}

// RepeatTokens: text's tokens (Tokenize), times over: a title's weight.
func RepeatTokens(text string, times int) []string {
	t := Tokenize(text)
	out := make([]string, 0, len(t)*times)
	for i := 0; i < times; i++ {
		out = append(out, t...)
	}
	return out
}

// TokensAndSquash: Tokenize(text) and Squash(text), folding the text once
// for both.
func TokensAndSquash(text string) ([]string, string) {
	f := fold(text)
	ws, _ := words(f)
	for i, w := range ws {
		ws[i] = stem(w)
	}
	return ws, strings.Join(strings.Fields(f), " ")
}

var stopwords = func() map[string]bool {
	stopwords := map[string]bool{}
	for _, w := range strings.Fields(`a an and are as at be been but by can could did do does for from had has have
how i if in into is me my of on or our so than that the their them then there
these they this those to was we were what when where which who whom why with
would you your about after before over under up down out
aber als am an auf aus bei bin bis bist da dann das dass dem den der des die
dies diese dieser doch du ein eine einem einen einer er es fur hab habe hat
hatte ich ihr im in ist ja mich mir mit nach nicht noch nur ob oder sich sie
sind so uber um und uns von vor war waren was welche welcher wenn wer wie wir
wo zu zum zur`) {
		stopwords[w] = true
	}
	return stopwords
}()

// queryWords: the folded words of a query but the stopwords, unless that
// leaves none; each once, at most maxQueryWords.
func queryWords(query string) []string {
	ws, _ := words(fold(query))
	var kept, all []string
	seen := map[string]bool{}
	for _, w := range ws {
		if seen[w] {
			continue
		}
		seen[w] = true
		all = append(all, w)
		if !stopwords[w] {
			kept = append(kept, w)
		}
	}
	if kept == nil {
		kept = all
	}
	return kept[:min(len(kept), maxQueryWords)]
}
