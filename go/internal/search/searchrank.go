// How search ranks (docs/spec/search.md): the docs' BM25 ranking (Bm25),
// fused with their meaning hits from the semantic index (go/internal/semantic) for a
// question, or a lookup's words first (hybrid), the docs that say the
// query as a phrase moved to the front (phraseFirst), a page's sections
// capped, and the section a page's result opens (BestSections). The docs
// are made in searchdocs.go and indexed in searchindex.go; what a search
// calls, and what of its results an asker may see, is in retrieval.go.

package search

import (
	"sort"
	"strings"
	"zonewiki/internal/shared"
	"zonewiki/internal/tasksyntax"
	"zonewiki/internal/textsearch"
)

// fuseDepth: how deep each ranking goes into the fusion (semantic search).
const fuseDepth = 30

// phraseFirst: ranked with the docs containing the query as a phrase moved
// to the front (in BM25 order), including ones the ranking had cut off: a
// page saying exactly what was typed beats one that has the words apart.
func (sr *Search) phraseFirst(ranked []*SearchDoc, q *textsearch.Query, x *DocIndex, keep func(*SearchDoc) bool) []*SearchDoc {
	phrase := q.Phrase()
	if phrase == "" {
		return ranked
	}
	var hits []*SearchDoc
	first := map[*SearchDoc]bool{}
	passes := x.filter(sr, q, keep)
	for _, d := range x.searchWhereID(q.RankingText(), x.Count(), func(id int, d *SearchDoc) bool {
		return passes(id, d) && x.hasPhrase(sr, id, d, phrase)
	}) {
		hits = append(hits, d)
		first[d] = true
	}
	if hits == nil {
		return ranked
	}
	for _, d := range ranked {
		if !first[d] {
			hits = append(hits, d)
		}
	}
	return hits
}

// lookupWords: a query of at most this many words (stopwords counted) is a
// lookup of those words; a longer one is a question (hybrid).
const lookupWords = 3

// Hybrid: a query's ranking from its BM25 ranking and its meaning hits (best
// first). A question's is the two fused. A short query's (lookupWords),
// when docs hold every word of it (HaveAll, among the BM25 ones), starts
// with those in BM25 order and goes on with the rest in fused order, the
// docs found by meaning alone only when they are similar enough for a
// lookup (semantic.Index.LookupFloor). Fusion goes by ranks alone, so the doc most similar
// to a word came as high as the doc that says it most, and a lone word or a
// name is about as similar to any text as nonsense is: for "seccomp" that
// was the one page with the word and then twenty guesses; with more pages
// saying the word, guesses in between and the pages that were also among
// the guesses on top. A question is the other way round: any doc holds some
// of its words and meaning finds the answer (putting the docs with all of a
// question's words first lost answers on a test set: ./run.sh eval). A
// lookup of a word the wiki doesn't have ("Ferien" for a page about
// vacation) keeps every meaning hit: they are all there is.
//
// Docs the fusion scores the same (ranks swapped between the two rankings,
// first and second or second and third; the best by words alone and the
// best by meaning alone) go by meaning for a question, by BM25 for a
// lookup: each by the ranking that kind of query trusts. A question's
// words are in many docs, in an order that says little (four sections of
// one page, each with the page's title and nothing else of the question,
// ranked by their lengths), and on the sample wiki meaning alone has the
// answer first for 53 of 68 questions, BM25 for 44 (tests/retrieval).
func (sr *Search) Hybrid(ranked []*SearchDoc, hits []docScore, q *textsearch.Query, x *DocIndex) []*SearchDoc {
	meaning := make([]*SearchDoc, len(hits))
	for i, h := range hits {
		meaning[i] = h.doc
	}
	text := q.RankingText()
	if len(textsearch.Tokenize(text)) > lookupWords {
		return textsearch.Fuse([][]*SearchDoc{meaning, ranked})
	}
	fused := textsearch.Fuse([][]*SearchDoc{ranked, meaning})
	byWord := make(map[*SearchDoc]bool, len(ranked))
	for _, d := range ranked {
		byWord[d] = true
	}
	var ids []int
	for id, d := range x.All() {
		if byWord[d] {
			ids = append(ids, id)
		}
	}
	first := map[*SearchDoc]bool{}
	for id := range x.Ix.HaveAll(text, ids) {
		first[x.Doc(id)] = true
	}
	if len(first) == 0 {
		return fused
	}
	floor := sr.Semantic.LookupFloor()
	guess := map[*SearchDoc]bool{}
	for _, h := range hits {
		guess[h.doc] = !byWord[h.doc] && h.score < floor
	}
	out := make([]*SearchDoc, 0, len(fused))
	for _, d := range ranked {
		if first[d] {
			out = append(out, d)
		}
	}
	for _, d := range fused {
		if !first[d] && !guess[d] {
			out = append(out, d)
		}
	}
	return out
}

// sectionsPerPage: how many sections of one page search_wiki's results hold
// at most. A page about the query filled the list with its sections (five
// of eight for a person's name), where the reader wants to see what else
// there is, and can read the page for more; with 3 no question of a test
// set lost its answer, with 2 one did (./run.sh eval).
const sectionsPerPage = 3

// capPerPage: docs without the sections of a page after its first n.
func capPerPage(docs []*SearchDoc, n int) []*SearchDoc {
	seen := map[string]int{}
	var out []*SearchDoc
	for _, d := range docs {
		if !d.IsTask() {
			if seen[d.Slug] >= n {
				continue
			}
			seen[d.Slug]++
		}
		out = append(out, d)
	}
	return out
}

// Bm25: the best `depth` docs by BM25 for the query's ranking text, among
// those that pass its filters (and keep, when given).
func (sr *Search) Bm25(x *DocIndex, q *textsearch.Query, depth int, keep func(*SearchDoc) bool) []*SearchDoc {
	text := q.RankingText()
	if !q.HasFilters() && keep == nil {
		return x.Search(text, depth)
	}
	return x.searchWhereID(text, depth, x.filter(sr, q, keep))
}

func firstN[T any](xs []T, n int) []T { return xs[:min(n, len(xs))] }

// RankedDocs: the `limit` best docs for the query by keywords. Docs that
// fail the query's filters, or keep when given, take no part.
func (sr *Search) RankedDocs(q *textsearch.Query, x *DocIndex, keep func(*SearchDoc) bool, limit int) []*SearchDoc {
	if strings.TrimSpace(q.RankingText()) == "" {
		if !q.Lists() {
			return nil
		}
		// Only filters ("edited:2026-09", "is:task in:dev"): everything
		// that passes, newest first. There are no words to rank by.
		var docs []*SearchDoc
		passes := x.filter(sr, q, keep)
		for id, d := range x.All() {
			if passes(id, d) {
				docs = append(docs, d)
			}
		}
		sort.SliceStable(docs, func(i, j int) bool { return docs[i].Date(sr) > docs[j].Date(sr) })
		return firstN(docs, limit)
	}
	// Each ranking goes as deep as the fused list must be long.
	depth := limit
	if sr.Semantic != nil {
		depth = max(fuseDepth, limit)
	}
	ranked := sr.Bm25(x, q, depth, keep)
	if sr.Semantic == nil {
		return firstN(sr.phraseFirst(ranked, q, x, keep), limit)
	}
	sr.Semantic.Poke()
	pages, tasks := map[string]*SearchDoc{}, []*SearchDoc(nil)
	passes := x.filter(sr, q, keep)
	for id, d := range x.All() {
		if !passes(id, d) {
			continue
		}
		if d.IsTask() {
			tasks = append(tasks, d)
		} else {
			pages[d.Slug] = d
		}
	}
	text := q.RankingText()
	var pageHits []docScore
	says := make(map[string]bool, len(pages))
	for slug, d := range pages {
		says[slug] = d.TaskRefs
	}
	for _, h := range sr.Semantic.SearchWhere(text, vectorsFor(says), depth) {
		pageHits = append(pageHits, docScore{pages[h.Slug], h.Score})
	}
	tHits := sr.TaskHits(text, tasks, depth)
	if pageHits == nil && tHits == nil {
		return firstN(sr.phraseFirst(ranked, q, x, keep), limit)
	}
	return firstN(sr.phraseFirst(sr.Hybrid(ranked, firstN(BySimilarity(pageHits, tHits), depth), q, x), q, x, keep), limit)
}

// vectorsFor: which of the semantic index's pages a search over docs looks
// at (the takes of semantic.Index.SearchWhere): those of the docs (says: each page, with whether its
// docs say tasks' titles, TaskRefs), and one whose vectors are of a text
// that says tasks' titles only when its docs say them too. A page's vectors
// may be of an earlier text than its docs' (the semantic index follows the
// pages on its own, after a save): vectors with a task's title in them rank
// a doc that only who sees tasks searches (PlaceOfDoc), and no other,
// whatever the page says now, so nothing of a task moves what a public
// wiki's visitor finds by meaning either. Asked where the vectors are
// scored, before the best are cut off, so the others are those a wiki
// without that page gives.
func vectorsFor(says map[string]bool) func(slug string, tasks bool) bool {
	return func(slug string, tasks bool) bool {
		docsSay, ok := says[slug]
		return ok && (docsSay || !tasks)
	}
}

// BestSections: for each page in slugs, the section a result should open:
// one whose own text has the query as a phrase, else the best BM25-scored
// section whose own text has a query word, else, for a page found by
// meaning, its most similar section. A page matched only by its title gets
// none (every section would match equally), so its link opens the top of
// the page.
//
//zone:complex 19
func (sr *Search) BestSections(rq *shared.Req, q *textsearch.Query, slugs map[string]bool) map[string]*SearchDoc {
	text := q.RankingText()
	x := sr.ChunkIndex(rq)
	ranked := x.SearchWhere(text, x.Count(), func(d *SearchDoc) bool { return !d.IsTask() && slugs[d.Slug] })
	best := map[string]*SearchDoc{}
	own := func(d *SearchDoc) string { // the section's own text
		body, _ := d.Body(sr)
		return d.Heading(sr) + "\n" + body
	}
	if phrase := q.Phrase(); phrase != "" {
		for _, d := range ranked {
			if best[d.Slug] == nil && strings.Contains(textsearch.Squash(own(d)), phrase) {
				best[d.Slug] = d
			}
		}
	}
	for _, d := range ranked {
		if best[d.Slug] == nil && textsearch.Matches(own(d), text) {
			best[d.Slug] = d
		}
	}
	if sr.Semantic != nil && len(best) < len(slugs) {
		rest := map[string]bool{}
		for slug := range slugs {
			if best[slug] == nil {
				rest[slug] = true
			}
		}
		byKey, says := map[string]*SearchDoc{}, map[string]bool{}
		for _, d := range x.All() {
			if !d.IsTask() && rest[d.Slug] {
				byKey[d.SemKey(sr)], says[d.Slug] = d, d.TaskRefs
			}
		}
		for _, h := range sr.Semantic.SearchChunksWhere(text, vectorsFor(says), max(len(byKey), 1)) {
			if d := byKey[h.ID]; d != nil && best[d.Slug] == nil {
				best[d.Slug] = d
			}
		}
	}
	return best
}

// BySimilarity: one semantic ranking from several (doc, similarity) lists,
// page sections and tasks: all come from the same model, so their cosine
// similarities compare directly.
// Open to the doors as a pure function of results.
//
//zone:door
func BySimilarity(hitLists ...[]docScore) []docScore {
	var all []docScore
	for _, hits := range hitLists {
		all = append(all, hits...)
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].score > all[j].score })
	return all
}

type docScore struct {
	doc   *SearchDoc
	score float64
}

// TaskHits: the semantic index's tasks among those given, as docs.
func (sr *Search) TaskHits(q string, tasks []*SearchDoc, limit int) []docScore {
	byKey := make(map[string]*SearchDoc, len(tasks))
	for _, d := range tasks {
		byKey[d.semTaskKey()] = d
	}
	var hits []docScore
	for _, h := range sr.Semantic.SearchTasks(q, tasksyntax.KeySet(byKey), limit) {
		hits = append(hits, docScore{byKey[h.ID], h.Score})
	}
	return hits
}
