// The words of a text a query matched, for highlights, and the excerpt
// around them.

package textsearch

import (
	"html"
	"sort"
	"strings"
	"sync"
)

// ---- matched words, excerpts ----

type analyzed struct {
	spans    []span
	folded   []string
	stems    []string
	distinct []string
	byLen    map[int][]string
}

// analyzeCache keeps analyze's answers: the same page or section text is
// matched against query after query, and splitting and stemming it was most
// of a search's time. Emptied when full (search._analyze's lru_cache).
var (
	analyzeMu    sync.Mutex
	analyzeCache = map[string]*analyzed{}
)

const analyzeCacheMax = 4096

func analyze(text string) *analyzed {
	analyzeMu.Lock()
	a := analyzeCache[text]
	analyzeMu.Unlock()
	if a != nil {
		return a
	}
	a = analyzeText(text)
	analyzeMu.Lock()
	if len(analyzeCache) >= analyzeCacheMax {
		clear(analyzeCache)
	}
	analyzeCache[text] = a
	analyzeMu.Unlock()
	return a
}

// analyzeText: a text's words (rune spans, folded, stems), its distinct
// stems sorted (prefix matches by bisection) and by length (typo candidates).
func analyzeText(text string) *analyzed {
	ws, spans := words(text)
	a := &analyzed{spans: spans, byLen: map[int][]string{}}
	seen := map[string]bool{}
	for _, w := range ws {
		f := fold(w)
		s := stem(f)
		a.folded, a.stems = append(a.folded, f), append(a.stems, s)
		if !seen[s] {
			seen[s] = true
			a.distinct = append(a.distinct, s)
		}
	}
	sort.Strings(a.distinct)
	for _, s := range a.distinct {
		n := RuneLen(s)
		a.byLen[n] = append(a.byLen[n], s)
	}
	return a
}

// matchSpans: the words of text the query matched as the index matches
// them (stem, prefix, else typo); a query of several words found as a
// phrase is one span, the only one.
//
//zone:complex 23
func matchSpans(text, query string) []span {
	a := analyze(text)
	qw, _ := words(query)
	for i := range qw {
		qw[i] = fold(qw[i])
	}
	if len(a.spans) == 0 || len(qw) == 0 {
		return nil
	}
	if n := len(qw); n > 1 {
		for i := 0; i+n <= len(a.folded); i++ {
			all := true
			for k := 0; k < n && all; k++ {
				all = a.folded[i+k] == qw[k]
			}
			if all {
				return []span{{a.spans[i].start, a.spans[i+n-1].end}}
			}
		}
	}
	terms := map[string]bool{}
	for _, w := range queryWords(query) {
		terms[stem(w)] = true
	}
	hits := map[string]bool{}
	for t := range terms {
		i := sort.SearchStrings(a.distinct, t)
		if i < len(a.distinct) && a.distinct[i] == t {
			hits[t] = true
		}
		if RuneLen(t) >= 3 {
			for ; i < len(a.distinct) && strings.HasPrefix(a.distinct[i], t); i++ {
				hits[a.distinct[i]] = true
			}
		}
	}
	if len(hits) == 0 {
		for t := range terms {
			n := RuneLen(t)
			if n < 4 {
				continue
			}
			var cands []string
			for l := (2*n + 2) / 3; l <= 3*n/2; l++ {
				cands = append(cands, a.byLen[l]...)
			}
			for _, c := range CloseMatches(t, cands, max(len(cands), 1), 0.8) {
				hits[c] = true
			}
		}
	}
	var out []span
	for i, s := range a.stems {
		if hits[s] {
			out = append(out, a.spans[i])
		}
	}
	return out
}

// MatchedWords: the distinct words (or the one phrase) of text the query
// matched, as written, at most limit.
func MatchedWords(text, query string, limit int) []string {
	r := []rune(text)
	var out []string
	seen := map[string]bool{}
	for _, s := range matchSpans(text, query) {
		w := strings.Join(strings.Fields(sliceRunes(r, s.start, s.end)), " ")
		if k := casefold(w); !seen[k] {
			seen[k] = true
			out = append(out, w)
		}
		if len(seen) >= limit {
			break
		}
	}
	return out
}

// Matches: whether text has a word the query matches.
func Matches(text, query string) bool { return len(matchSpans(text, query)) > 0 }

// Excerpt: escaped text around the first match, every match in it in <mark>;
// the text's start when nothing matches.
func Excerpt(text, query string) string {
	const before, after = 60, 90
	r := []rune(text)
	spans := matchSpans(text, query)
	if len(spans) == 0 {
		head := strings.TrimSpace(strings.ReplaceAll(sliceRunes(r, 0, min(150, len(r))), "\n", " "))
		if len(r) > 150 {
			return html.EscapeString(head) + "…"
		}
		return html.EscapeString(head)
	}
	start := max(0, spans[0].start-before)
	end := min(len(r), spans[0].end+after)
	var out strings.Builder
	pos := start
	for _, s := range spans {
		if s.start < start || s.end > end {
			continue
		}
		out.WriteString(html.EscapeString(sliceRunes(r, pos, s.start)))
		out.WriteString("<mark>" + html.EscapeString(sliceRunes(r, s.start, s.end)) + "</mark>")
		pos = s.end
	}
	out.WriteString(html.EscapeString(sliceRunes(r, pos, end)))
	snippet := strings.ReplaceAll(out.String(), "\n", " ")
	if start > 0 {
		snippet = "…" + snippet
	}
	if end < len(r) {
		snippet += "…"
	}
	return snippet
}
