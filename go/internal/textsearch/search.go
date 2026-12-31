// Lexical search: folding, stemming, the query syntax and
// its filters, BM25 with prefix and typo expansion, the words a query
// matched, excerpts. Ported from the Python Zonewiki, checked against it on a
// wiki: the same results on 11,094 queries.
//
// Offsets into a text (spans, excerpt windows) are counted in runes, as
// the browser counts characters.
//
// Here are the numbers of the ranking and of what a query may cost, the
// search of an index (the query's words expanded, the hits scored) and the
// fusion of two rankings. Folding, stems and tokens are words.go's, the query
// syntax query.go's, the index and its layers index.go's (in a file:
// indexfile.go), matched words and excerpts excerpt.go's.
package textsearch

import (
	"iter"
	"math"
	"slices"
	"sort"
	"strings"
)

// TitleWeight: title tokens go into a document this many extra times.
const TitleWeight = 3

const (
	bm25K1       = 1.5
	bm25B        = 0.75
	prefixWeight = 0.8
	fuzzyWeight  = 0.5
)

// What a query may cost: a search is a few words, and each word that
// matches nothing is looked for among every word of the index as a close
// typo, so a query as long as a URL may be (a megabyte) kept a processor
// busy for hours, a visitor's on a public wiki too.
const (
	// MaxQueryChars: how long a query is; ParseQuery cuts it there (at a
	// space, so no word is cut), an assistant's tools refuse a longer one.
	MaxQueryChars = 500
	// maxQueryWords: the distinct words a query ranks by (queryWords).
	maxQueryWords = 32
	// fuzzyWords: how many of a query's words that match nothing are looked
	// for as close typos (expand).
	fuzzyWords = 8
)

// df: how many documents hold the term.
func (ix *Index) df(t string) int {
	df := ix.base.df(t)
	if o := ix.over; o != nil {
		if o.rm != nil {
			df -= o.rm.df[t]
		}
		for _, at := range o.layers {
			df += at.Layer.df(t)
		}
	}
	return df
}

// idf: a term's weight, from how many of n documents hold it.
func idf(n, df int) float64 {
	return math.Log(1 + (float64(n)-float64(df)+0.5)/(float64(df)+0.5))
}

// idfOf: a term's weight, from its document frequency among the documents
// the search is over.
func (ix *Index) idfOf(t string) float64 {
	if ix.over == nil {
		return idf(ix.n, ix.base.df(t))
	}
	return idf(ix.over.n, ix.df(t))
}

func (ix *Index) hasTerm(t string) bool { return ix.df(t) > 0 }

func (ix *Index) docLen(doc int) int {
	if doc < ix.n {
		return ix.base.docLen(doc)
	}
	at, i := ix.over.layerOf(doc)
	return at.Layer.s.docLen(i)
}

// place: where the document comes in the order equal scores go by.
func (ix *Index) place(doc int) int {
	switch o := ix.over; {
	case o == nil:
	case doc < ix.n:
		if o.pos != nil {
			return int(o.pos[doc])
		}
	default:
		if at, i := o.layerOf(doc); at.Pos != nil {
			return int(at.Pos[i])
		}
	}
	return doc
}

// before: a ranks ahead of b: the higher score, else the document that comes
// first (its place in the order, for an index with changes, else its number).
func (ix *Index) before(a, b Hit) bool {
	if a.Score != b.Score {
		return a.Score > b.Score
	}
	return ix.place(a.Doc) < ix.place(b.Doc)
}

type weighted struct {
	term   string
	weight float64
}

// fuzzyTerms: every term a document left holds, each once, for typo matching.
func (ix *Index) fuzzyTerms() iter.Seq[string] {
	o := ix.over
	if o == nil {
		return ix.base.terms("")
	}
	return func(yield func(string) bool) {
		for t := range ix.base.terms("") {
			if (o.rm == nil || !o.rm.gone[t]) && !yield(t) {
				return
			}
		}
		for k, at := range o.layers {
		terms:
			for _, t := range at.Layer.newTerms(ix.base, o.rm) {
				for _, earlier := range o.layers[:k] {
					if earlier.Layer.df(t) > 0 {
						continue terms // said already
					}
				}
				if !yield(t) {
					return
				}
			}
		}
	}
}

// expand: query tokens as (term, weight): exact 1.0, prefix 0.8, and when
// neither hits, close typos 0.5 (for the first fuzzy such tokens: each
// looks through every term); the best weight per term, in the order terms
// were first found.
//
//zone:complex 18
func (ix *Index) expand(qTokens []string, fuzzy int) []weighted {
	var out []weighted
	at := map[string]int{}
	bump := func(term string, w float64) {
		if i, ok := at[term]; ok {
			if w > out[i].weight {
				out[i].weight = w
			}
			return
		}
		at[term] = len(out)
		out = append(out, weighted{term, w})
	}
	for _, t := range qTokens {
		matched := false
		if ix.hasTerm(t) {
			bump(t, 1.0)
			matched = true
		}
		if RuneLen(t) >= 3 {
			// The words starting with it, the index's and each layer's, in
			// the order of one index over them all.
			var found []string
			starting := func(terms iter.Seq[string]) {
				for v := range terms {
					if !strings.HasPrefix(v, t) {
						return
					}
					if v != t {
						found = append(found, v)
					}
				}
			}
			starting(ix.base.terms(t))
			if ix.over != nil && len(ix.over.layers) > 0 {
				for _, at := range ix.over.layers {
					starting(at.Layer.terms(t))
				}
				sort.Strings(found)
				found = slices.Compact(found)
			}
			for _, v := range found {
				if ix.hasTerm(v) {
					bump(v, prefixWeight)
					matched = true
				}
			}
		}
		if !matched && RuneLen(t) >= 4 && fuzzy > 0 {
			fuzzy--
			for _, c := range closeMatchesIn(t, ix.fuzzyTerms(), 3, 0.8) {
				bump(c, fuzzyWeight)
			}
		}
	}
	return out
}

type Hit struct {
	Doc   int     `json:"doc"`
	Score float64 `json:"score"`
}

// Search: the best `limit` documents for the query, by BM25.
func (ix *Index) Search(query string, limit int) []Hit { return ix.SearchWhere(query, limit, nil) }

// topHits: the best limit hits, in order. For a few, one pass keeping a
// short sorted list instead of sorting every hit.
func (ix *Index) topHits(hits []Hit, limit int) []Hit {
	if limit >= len(hits) || limit > 64 {
		sort.Slice(hits, func(x, y int) bool { return ix.before(hits[x], hits[y]) })
		return hits[:min(limit, len(hits))]
	}
	top := make([]Hit, 0, limit)
	for _, h := range hits {
		if len(top) == limit && !ix.before(h, top[limit-1]) {
			continue
		}
		i := sort.Search(len(top), func(i int) bool { return ix.before(h, top[i]) })
		if len(top) < limit {
			top = append(top, Hit{})
		}
		copy(top[i+1:], top[i:])
		top[i] = h
	}
	return top
}

// SearchWhere: Search among the documents accept is true for (nil: all). A
// document is asked once, and one that is refused is not scored: the same
// hits and scores as filtering Search's list, without ranking and sorting
// what would be thrown away.
//
//zone:complex 19
func (ix *Index) SearchWhere(query string, limit int, accept func(doc int) bool) []Hit {
	var qTokens []string
	for _, w := range queryWords(query) {
		if t := stem(w); !slices.Contains(qTokens, t) {
			qTokens = append(qTokens, t)
		}
	}
	if len(qTokens) == 0 || ix.docCount() == 0 {
		return nil
	}
	var asked []int8 // per document: 0 not asked yet, 1 accepted, 2 refused
	if accept != nil {
		asked = make([]int8, ix.numbers())
	}
	scores := map[int]float64{}
	for _, tw := range ix.expand(qTokens, fuzzyWords) {
		idf := ix.idfOf(tw.term)
		// first: the number of the postings' document 0 (a layer's; the
		// index's own are numbered from 0); dead: which of them are left
		// out, by their number among themselves (nil: none).
		score := func(postings []posting, first int, dead []bool) {
			for _, p := range postings {
				if dead != nil && dead[p.doc] {
					continue
				}
				doc := first + int(p.doc)
				if accept != nil {
					if asked[doc] == 0 {
						asked[doc] = 2
						if accept(doc) {
							asked[doc] = 1
						}
					}
					if asked[doc] == 2 {
						continue
					}
				}
				f := float64(p.tf)
				denom := f + bm25K1*(1-bm25B+bm25B*float64(ix.docLen(doc))/ix.avgdl)
				scores[doc] += tw.weight * idf * (f * (bm25K1 + 1) / denom)
			}
		}
		if ix.over == nil {
			score(ix.base.postings(tw.term), 0, nil)
			continue
		}
		score(ix.base.postings(tw.term), 0, ix.over.rm.deadDocs())
		for k, at := range ix.over.layers {
			score(at.Layer.s.postings(tw.term), ix.over.first[k], at.Layer.rm.deadDocs())
		}
	}
	hits := make([]Hit, 0, len(scores))
	for i, s := range scores {
		if s > 0 {
			hits = append(hits, Hit{i, s})
		}
	}
	if len(hits) == 0 {
		return nil
	}
	return ix.topHits(hits, limit)
}

// HaveAll: which of docs hold every word of the query, each word by its stem
// or as the start of a word, as Search finds it. A close typo, which Search
// falls back on, doesn't count: "Ferien" isn't in a doc that says "serien".
// Stopwords don't count, as in Search. Nil for a query without words.
//
//zone:complex 16
func (ix *Index) HaveAll(query string, docs []int) map[int]bool {
	var tokens []string
	for _, w := range queryWords(query) {
		if t := stem(w); !slices.Contains(tokens, t) {
			tokens = append(tokens, t)
		}
	}
	if len(tokens) == 0 || ix.docCount() == 0 {
		return nil
	}
	// Per doc, how many of the words so far it holds: it stays in the running
	// only while that is all of them.
	found := make(map[int]int, len(docs))
	for _, d := range docs {
		found[d] = 0
	}
	for i, t := range tokens {
		mark := func(postings []posting, first int) {
			for _, p := range postings {
				if n, ok := found[first+int(p.doc)]; ok && n == i {
					found[first+int(p.doc)] = i + 1
				}
			}
		}
		for _, tw := range ix.expand([]string{t}, 0) { // a typo's guess is not the word
			if tw.weight <= fuzzyWeight {
				continue
			}
			mark(ix.base.postings(tw.term), 0)
			if ix.over != nil {
				for k, at := range ix.over.layers {
					mark(at.Layer.s.postings(tw.term), ix.over.first[k])
				}
			}
		}
	}
	all := map[int]bool{}
	for d, n := range found {
		if n == len(tokens) {
			all[d] = true
		}
	}
	return all
}

// numbers: one past the highest number a document has.
func (ix *Index) numbers() int {
	if ix.over != nil {
		return ix.over.end
	}
	return ix.n
}

// docCount: how many documents a search is over.
func (ix *Index) docCount() int {
	if ix.over != nil {
		return ix.over.n
	}
	return ix.n
}

// Fuse: reciprocal rank fusion of ranked lists (best first); an item high
// in several lists beats one high in a single list. Ties keep the order
// items were first seen in, so the first list wins them.
func Fuse[T comparable](rankings [][]T) []T {
	const rrfK = 60
	scores := map[T]float64{}
	var order []T
	for _, ranking := range rankings {
		for rank, k := range ranking {
			if _, ok := scores[k]; !ok {
				order = append(order, k)
			}
			scores[k] += 1.0 / float64(rrfK+rank+1)
		}
	}
	sort.SliceStable(order, func(x, y int) bool { return scores[order[x]] > scores[order[y]] })
	return order
}
