// The index BM25 ranks over, in maps or a mapped file (store), with what is
// layered over it or removed from it for one asker.

package textsearch

import (
	"iter"
	"maps"
	"slices"
	"sort"
	"sync"
)

// ---- BM25 ----

// posting: 32 bits are plenty, and a big wiki holds millions of these.
type posting struct{ doc, tf int32 }

// store: the documents an Index was built over, as the Index reads them:
// maps in memory (NewIndexOf) or a file (OpenIndex). Only read, by any number
// of searches at once.
type store interface {
	docCount() int
	tokenCount() int
	docLen(doc int) int
	df(t string) int                    // how many documents hold t (0: none)
	postings(t string) []posting        // the documents holding t, in order; not to be changed
	terms(from string) iter.Seq[string] // the terms from `from` on, sorted
	all() iter.Seq2[string, []posting]  // every term and its postings, not to be kept past the next
}

// mapStore: a store in memory.
type mapStore struct {
	total  int
	lens   []int
	byTerm map[string][]posting
	vocab  []string // sorted
}

func (m *mapStore) docCount() int               { return len(m.lens) }
func (m *mapStore) tokenCount() int             { return m.total }
func (m *mapStore) docLen(doc int) int          { return m.lens[doc] }
func (m *mapStore) df(t string) int             { return len(m.byTerm[t]) }
func (m *mapStore) postings(t string) []posting { return m.byTerm[t] }

func (m *mapStore) terms(from string) iter.Seq[string] {
	return slices.Values(m.vocab[sort.SearchStrings(m.vocab, from):])
}

func (m *mapStore) all() iter.Seq2[string, []posting] {
	return func(yield func(string, []posting) bool) {
		for _, t := range m.vocab {
			if !yield(t, m.byTerm[t]) {
				return
			}
		}
	}
}

// Index is search.SearchIndex over documents' tokens.
type Index struct {
	base  store
	n     int // the base's documents
	avgdl float64
	over  *overlay // changes to the documents, searched along with them (View)
}

// overlay: changes to an Index's documents that leave it as it is (View):
// some of its documents left out (rm), others added after them in layers,
// each layer's numbered on from the one before (the first from ix.n). A
// search with them uses the statistics of the documents that are left, as
// if one index were built over those alone; the Index itself, which others
// search, never learns of them. It holds no document's words itself: what
// is left out and each layer are made once and shared by every overlay that
// names them, so an overlay costs a few words, whatever the index's size.
type overlay struct {
	rm       *Removed  // the Index's documents left out (nil: none)
	layers   []LayerAt // the documents added
	first    []int     // each layer's first document's number
	end      int       // one past the last document's number
	n, total int       // the documents left, their tokens
	pos      []int32   // each of the Index's documents' place in the order ties go by (nil: its number)
}

// Layer: documents to search along with an Index's (View), numbered among
// themselves from 0: their lengths and what they hold, in memory (NewLayer)
// or an index's own, a file's too (Index.Layer), some of them left out
// (rm). Made once and only read after, so any number of views, of any
// number of viewers, share one: a group's pages are one layer for all its
// members.
type Layer struct {
	s  store
	rm *Removed // its documents left out (nil: none): they keep their numbers, and no search reaches them

	mu     sync.Mutex
	newFor newKey   // which Index, and what is left out of it, newTo is for
	newTo  []string // the terms no document left of that Index holds
}

type newKey struct {
	base store
	rm   *Removed
}

// LayerAt: a layer in a view, with each of its documents' place in the
// order ties go by (nil: its number).
type LayerAt struct {
	Layer *Layer
	Pos   []int32
}

// NewLayer: the layer of n documents, asking for each one's tokens in turn.
func NewLayer(n int, tokensOf func(i int) []string) *Layer {
	return &Layer{s: newMapStore(n, tokensOf)}
}

// Layer: ix's documents (an index as it was built or opened, not a view)
// as a layer of another index's view, numbered as in ix, without those rm
// (ix.Without) leaves out: a place's index, which may be a file, searched
// along with another place's by who sees both.
func (ix *Index) Layer(rm *Removed) *Layer { return &Layer{s: ix.base, rm: rm} }

// newMapStore: the store of n documents in memory, asking for each one's
// tokens in turn and keeping none of them.
func newMapStore(n int, tokensOf func(i int) []string) *mapStore {
	l := &mapStore{byTerm: map[string][]posting{}, lens: make([]int, 0, n)}
	for i := range n {
		toks := tokensOf(i)
		tf, order := map[string]int{}, []string{}
		for _, t := range toks {
			if tf[t] == 0 {
				order = append(order, t)
			}
			tf[t]++
		}
		l.lens = append(l.lens, len(toks))
		l.total += len(toks)
		for _, t := range order {
			l.byTerm[t] = append(l.byTerm[t], posting{int32(i), int32(tf[t])})
		}
	}
	l.vocab = slices.Sorted(maps.Keys(l.byTerm))
	return l
}

// Len: how many numbers the layer's documents take, those left out too.
func (l *Layer) Len() int { return l.s.docCount() }

// count, tokens: the documents a search of the layer is over, and their
// lengths together.
func (l *Layer) count() int {
	if l.rm != nil {
		return l.s.docCount() - l.rm.count
	}
	return l.s.docCount()
}

func (l *Layer) tokens() int {
	if l.rm != nil {
		return l.s.tokenCount() - l.rm.tokens
	}
	return l.s.tokenCount()
}

// df: how many of the layer's documents that are left hold the term.
func (l *Layer) df(t string) int {
	df := l.s.df(t)
	if df > 0 && l.rm != nil {
		df -= l.rm.df[t]
	}
	return df
}

// terms: the terms the layer's documents that are left hold, from `from`
// on, sorted.
func (l *Layer) terms(from string) iter.Seq[string] {
	if l.rm == nil {
		return l.s.terms(from)
	}
	return func(yield func(string) bool) {
		for t := range l.s.terms(from) {
			if !l.rm.gone[t] && !yield(t) {
				return
			}
		}
	}
}

// newTerms: the layer's terms that no document left of the index with base
// (without rm) holds: what typo matching looks through beside the index's
// own. Worked out once for an index and what is left out of it.
func (l *Layer) newTerms(base store, rm *Removed) []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	if key := (newKey{base, rm}); l.newFor != key {
		var out []string
		for t := range l.terms("") {
			if base.df(t) == 0 || rm != nil && rm.gone[t] {
				out = append(out, t)
			}
		}
		l.newFor, l.newTo = key, out
	}
	return l.newTo
}

// Removed: documents of an Index left out of a search (View): which, and
// what that takes from the index's statistics. Made once (Without) and only
// read after.
type Removed struct {
	dead   []bool          // by the document's number
	df     map[string]int  // for each term, how many of them hold it
	gone   map[string]bool // terms no document left holds
	count  int
	tokens int // their lengths together
}

// Without: the documents dead names, as what a view of ix leaves out. Nil
// for none. One pass over all of ix's postings (the tokens aren't kept),
// once per change, not per search or viewer.
func (ix *Index) Without(dead map[int]bool) *Removed {
	if len(dead) == 0 {
		return nil
	}
	rm := &Removed{dead: make([]bool, ix.n), df: map[string]int{}, gone: map[string]bool{}, count: len(dead)}
	for id := range dead {
		rm.dead[id] = true
		rm.tokens += ix.base.docLen(id)
	}
	for t, ps := range ix.base.all() {
		n := 0
		for _, p := range ps {
			if rm.dead[p.doc] {
				n++
			}
		}
		if n > 0 {
			rm.df[t] = n
			if n == len(ps) {
				rm.gone[t] = true
			}
		}
	}
	return rm
}

func newIndex(s store) *Index {
	ix := &Index{base: s, n: s.docCount()}
	if ix.n > 0 {
		ix.avgdl = float64(s.tokenCount()) / float64(ix.n)
	}
	return ix
}

func NewIndex(tokens [][]string) *Index {
	return NewIndexOf(len(tokens), func(i int) []string { return tokens[i] })
}

// NewIndexOf: the index of n documents, asking for each one's tokens in turn
// and keeping none of them: they'd be many times what the index holds.
func NewIndexOf(n int, tokensOf func(i int) []string) *Index {
	return newIndex(newMapStore(n, tokensOf))
}

// WithExtra: ix with more documents, numbered after its own.
func (ix *Index) WithExtra(tokens [][]string) *Index { return ix.With(nil, tokens, nil) }

// With: ix without the documents dead names and with the extra ones (their
// tokens), numbered from ix.n, searched as if one index were built over the
// documents left: the same scores, the same hits. pos is each document's
// place among them (by number, the extra ones after ix's), which equal
// scores are ordered by; nil: the number. View, for one layer made here.
func (ix *Index) With(dead map[int]bool, extra [][]string, pos []int32) *Index {
	var layers []LayerAt
	var basePos []int32
	if pos != nil {
		basePos = pos[:ix.n]
	}
	if len(extra) > 0 {
		at := LayerAt{Layer: NewLayer(len(extra), func(i int) []string { return extra[i] })}
		if pos != nil {
			at.Pos = pos[ix.n:]
		}
		layers = []LayerAt{at}
	}
	return ix.View(ix.Without(dead), basePos, layers)
}

// View: ix (an index as it was built or opened, not itself a view) without
// the documents rm leaves out and with the layers' documents, the first
// layer's numbered from ix.n and each next one's on from there, searched as
// if one index were built over the documents left: the same scores, the
// same hits. pos is each of ix's documents' place in the order equal scores
// go by, and a layer's Pos its documents' (nil: the number). ix, rm and the
// layers are not changed, only read: a view is made per search where the
// viewers differ, and costs nothing that grows with the index.
func (ix *Index) View(rm *Removed, pos []int32, layers []LayerAt) *Index {
	if rm == nil && len(layers) == 0 && pos == nil {
		return ix
	}
	o := &overlay{rm: rm, layers: layers, pos: pos, n: ix.n, total: ix.base.tokenCount(), end: ix.n}
	if rm != nil {
		o.n, o.total = o.n-rm.count, o.total-rm.tokens
	}
	for _, at := range layers {
		o.first = append(o.first, o.end)
		o.end += at.Layer.Len()
		o.n += at.Layer.count()
		o.total += at.Layer.tokens()
	}
	cp := *ix
	cp.over = o
	cp.avgdl = 0
	if o.n > 0 {
		cp.avgdl = float64(o.total) / float64(o.n)
	}
	return &cp
}

// layerOf: which layer the document numbered doc (not one of the Index's
// own) is in, and its number there.
func (o *overlay) layerOf(doc int) (LayerAt, int) {
	k := len(o.first) - 1
	for k > 0 && doc < o.first[k] {
		k--
	}
	return o.layers[k], doc - o.first[k]
}

// deadDocs: which documents are left out, by number; nil for none.
func (rm *Removed) deadDocs() []bool {
	if rm == nil {
		return nil
	}
	return rm.dead
}

// DocsWith: the documents holding the term, those With left out too, which no
// search reaches.
func (ix *Index) DocsWith(t string) []int {
	var docs []int
	for _, p := range ix.base.postings(t) {
		docs = append(docs, int(p.doc))
	}
	if ix.over != nil {
		for k, at := range ix.over.layers {
			for _, p := range at.Layer.s.postings(t) {
				docs = append(docs, ix.over.first[k]+int(p.doc))
			}
		}
	}
	return docs
}
