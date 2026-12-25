// The wiki's search (package search, the layer between content and the
// wiki): the type Search, which holds what the process keeps for it beside
// the wiki's files (the semantic index, the docs' and indexes' caches, the
// query log's lock), and New, which makes it on the wiki's content.

package search

import (
	"sync"
	"sync/atomic"
	"zonewiki/internal/content"
	"zonewiki/internal/semantic"
	"zonewiki/internal/tasks"
)

// Search is a wiki's search: what the process keeps for it beside the
// files, on the wiki's content. Made by New, held in Wiki's field Search
// beside the same Content, and handed on as a pointer, never copied: its locks
// are its own. Its methods' receiver is sr; a method of another type that
// reaches it takes sr *Search first (p.SeenBy(sr, user); a caller above
// hands it wk.Search).
type Search struct {
	// Content: the wiki's pages and tasks (content.Content), the same one
	// Wiki holds as its field Content. Embedded, so its fields and methods are search's, and
	// the store's and access's through it (sr.Cfg, sr.CanSee(…)). None of
	// Search's own names is one of theirs (TestNoLayerShadowsWhatItEmbeds),
	// so sr.X reaches each as it was.
	*content.Content

	// Semantic is the index ZONE_SEMANTIC_SEARCH turns on, nil when it is
	// off: then search is by keywords only and pages have no Related
	// section. Set once, before the wiki answers a request (main; a test,
	// before it searches); the index has its own locks.
	Semantic *semantic.Index

	// DocTexts: the texts of pages and sections read again from their
	// files, and the docs' texts squashed; its own lock.
	DocTexts TextCache
	// SearchDocCache: every page's BM25 doc (PageSearchDocs), until its
	// file changes; its own lock.
	SearchDocCache PageCache[*SearchDoc]
	// TaskDocs: every task's BM25 doc (TaskSearchDocs), each made of its
	// task's record, as of the records it was made of (of); under Mu, which
	// is taken before TaskRecs.Mu, never after.
	TaskDocs struct {
		Mu   sync.Mutex
		of   []*tasks.TaskRecord
		Docs []*SearchDoc
		Done bool
	}
	// viewTokens: the tokens of the task docs that are in no index file: a
	// user's own private tasks, and what changed since a place's base was
	// written. A layer is made again whenever one of its docs changes, and
	// a task's tokens come from its file: without this each of them read a
	// user's private archives again. Kept by the docs' keys (what their
	// tokens are made from), up to viewTokensMax tokens; past it, it starts
	// over. Its own lock.
	viewTokens tokenCache
	// SearchIndexCache, ChunkIndexCache: the page search's index and the
	// section index's (IndexCache), each with the name of its places'
	// files; each its own lock.
	SearchIndexCache, ChunkIndexCache IndexCache
	// ChunkDocCache: every page's sections as BM25 docs (ChunkDocs), until
	// its file changes; its own lock.
	ChunkDocCache PageCache[[]*SearchDoc]
	// queryLogMu: one line is written to the query log at a time
	// (LogQuery).
	queryLogMu sync.Mutex
	// PageReads counts the pages read from their files for search's docs
	// and their texts (a test's measure).
	PageReads atomic.Int64
}

// New: the search of the wiki whose content is cn, keeping nothing
// yet but its indexes' file names.
// Only the wiki makes its one: a second would have its own caches and
// semantic index, which the wiki's writes don't keep current.
func New(cn *content.Content) *Search {
	return &Search{
		Content:          cn,
		SearchIndexCache: IndexCache{File: "pages.idx"},
		ChunkIndexCache:  IndexCache{File: "sections.idx"},
	}
}
