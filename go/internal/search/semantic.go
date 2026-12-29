// What the wiki hands the semantic index (go/internal/semantic): its
// pages (read through the store) and their texts as embedded, its tasks, the settings'
// floor; the index that ZONE_SEMANTIC_SEARCH or --semantic-test asks for,
// and how content search works now, for the search dialog.

package search

import (
	"context"
	"maps"
	"math"
	"strings"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/semantic"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/tasksyntax"
)

// SemanticSource: what the semantic index is handed of the wiki. Each is
// asked when the index needs it, so a page saved, a task changed or a
// reload of the settings is seen.
func (sr *Search) SemanticSource() semantic.Source {
	return semantic.Source{Files: sr.semanticFiles, ReadText: sr.semanticRead, Text: sr.SemanticText,
		TaskRefs: tasksyntax.TaskRefRE.MatchString, Tasks: sr.semanticTasks, MinScore: sr.semanticMinScore}
}

// semanticMinScore: the settings file's semantic-min-score as the settings
// are now; nil when it isn't set (the model's floor holds).
func (sr *Search) semanticMinScore() *float64 {
	if s := sr.Settings(); s != nil {
		return s.SemanticMinScore
	}
	return nil
}

// semanticFiles: the wiki's pages, by slug, each with its stamp, and their
// slugs in one order (shared.Req.StatsApart, inPartOrder), and which
// others can't be told gone, as their space couldn't be listed; the error
// of a listing that says nothing of any page. It touches no index state.
func (sr *Search) semanticFiles() (map[string]semantic.File, []string, func(slug string) bool, error) {
	stats, unlisted, err := (*shared.Req)(nil).StatsApart(sr.Content.Shared)
	if err != nil {
		return nil, nil, nil, err
	}
	current := map[string]semantic.File{}
	stats = sr.inPartOrder(stats)
	order := make([]string, 0, len(stats))
	for _, p := range stats {
		current[p.Slug] = semantic.File{Path: p.Path, Stamp: p.At.String()}
		order = append(order, p.Slug)
	}
	return current, order, unlisted.Has, nil
}

// semanticRead: the text of the page whose file is path (semanticFiles'
// Path, the listing's), read through the store as every page's text is
// (PerPage's), never from the disk itself: a store keeps no page as a
// file (the SQLite store), or holds its files to its own rules (no link
// on the way). A path outside the wiki is no page.
func (sr *Search) semanticRead(path string) (string, error) {
	rel, ok := sr.WikiRel(path)
	if !ok || !strings.HasSuffix(rel, ".md") {
		return "", storage.ErrNotExist
	}
	text, _, err := sr.PageStore().Read(context.Background(), strings.TrimSuffix(rel, ".md"))
	return text, err
}

// relatedShown: how many pages RelatedPages gives.
const relatedShown = 5

// RelatedPages: the pages most similar in meaning to slug, best first
// (semantic search only): of listed, the slugs of the door's own listing,
// those rq shows, asked before the top five, so they are five its user may
// see. Pages linked either way are left out (linking: those that link to
// it); the point is connections not written down yet. Whether the asker
// may read slug itself the door has asked.
func (sr *Search) RelatedPages(rq *shared.Req, slug string, listed map[string]bool, linking []pagefiles.PageRef) []semantic.IDScore {
	// A page with [[task:…]] has its tasks' titles in its vector
	// (SemanticText): to a visitor, who sees no task, it is related to
	// nothing and nothing to it (visitorSkips), or what is next to what would
	// tell of a title.
	if sr.Semantic == nil || sr.visitorSkips(rq, slug) {
		return nil
	}
	sr.Semantic.Poke()
	linked := map[string]bool{}
	maps.Copy(linked, sr.PageMetaEntryOf(slug).Targets)
	for _, b := range linking {
		linked[b.Slug] = true
	}
	// And a page's vector may be of an earlier text than the page's now, so
	// the vectors are asked too: none of a text that says tasks' titles is
	// compared for a visitor, whatever the page says now.
	plain := SeesNoTask(rq)
	return sr.Semantic.RelatedWhere(slug, func(other string, tasks bool) bool {
		if plain && tasks {
			return false
		}
		return other == slug || listed[other] && !sr.HiddenPage(rq, other) && !sr.visitorSkips(rq, other)
	}, linked, relatedShown)
}

// semanticTasks: every task for the index, each embedded as its
// search text (title, notes and #tags), and whether they are all there are
// (not where someone's couldn't be read).
func (sr *Search) semanticTasks() ([]semantic.Task, bool) {
	docs, _, _, whole := sr.taskDocs()
	out := make([]semantic.Task, len(docs))
	for i, d := range docs {
		out[i] = semantic.Task{ID: d.semTaskKey(), Hash: d.Tk.Sum, Text: func() string { text, _ := d.TaskText(); return text }}
	}
	return out, whole
}

// SemanticFromEnv: the index ZONE_SEMANTIC_SEARCH asks for, its worker not
// started, or nil (keywords only). A bad setting is logged, not fatal; the
// model is loaded (and, where its files are missing, downloaded) when the
// index first embeds.
func (sr *Search) SemanticFromEnv(getenv func(string) string) *semantic.Index {
	model, err := semantic.ParseSpec(getenv("ZONE_SEMANTIC_SEARCH"))
	if err != nil {
		semantic.Logf("%v", err)
		return nil
	}
	if model == "" {
		return nil
	}
	emb := semantic.NewModelEmbedder(semantic.ModelDir(getenv))
	semantic.Logf("semantic search on, model %s", emb.Name())
	return semantic.NewIndex(emb, sr.StatePath("index", "embeddings.json"),
		sr.SemanticSource(), math.NaN(), math.NaN(), math.NaN(), semantic.RelatedMinChars)
}

// SemanticStatus: how content search works now, for the search dialog:
// "on" (by keywords and meaning), "indexing" (the wiki isn't embedded
// yet), "failed" (the model fails) or "off" (ZONE_SEMANTIC_SEARCH off).
// The last three search by keywords only.
func (sr *Search) SemanticStatus() string {
	switch {
	case sr.Semantic == nil:
		return "off"
	case sr.Semantic.Failing():
		return "failed"
	case sr.Semantic.Ready():
		return "on"
	}
	return "indexing"
}

// SemanticForTest: the index --semantic-test's spec asks for
// (semantic.ForTest), its cache file the wiki's.
func (sr *Search) SemanticForTest(spec string) (*semantic.Index, error) {
	return semantic.ForTest(spec, sr.StatePath("index", "embeddings.json"), sr.SemanticSource())
}
