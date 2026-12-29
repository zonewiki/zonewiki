// Search and retrieval (docs/spec/search.md), what a search calls: the
// browser's (its results as a page lists them are retrievalweb.go's) and an
// assistant's (retrieve: sections rather than pages), with what is asked of
// each doc (the query's filters, is: and in:, a phrase) and what an asker
// may see of the results (DocHider, visitorSkips), a result's line under
// its title and the query log. What is indexed, the docs made from pages and
// tasks, is in searchdocs.go; the index of each place's docs, and which a
// search reads, in searchindex.go; how the rankings, by words and by
// meaning (go/internal/semantic), become one list in searchrank.go.

package search

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/tasksyntax"
	"zonewiki/internal/textsearch"
)

// DocVisible: user may see the search doc d (a page's, or a task's).
func (sr *Search) DocVisible(user access.Asker, d *SearchDoc) bool {
	if d.IsTask() {
		t := d.Task()
		return sr.CanSeeTask(user, &t)
	}
	return sr.CanSee(user, d.Slug)
}

// hasPhrase: d, number id in x (-1: not known), has the phrase in its text
// squashed: the copy in the index file when there is one, else its own.
func (x *DocIndex) hasPhrase(sr *Search, id int, d *SearchDoc, phrase string) bool {
	if has, known := x.Ix.TextHas(id, phrase); known {
		return has
	}
	return d.HasPhrase(sr, phrase)
}

// filter: whether a doc (with its number in x; -1: not known) takes part in
// a search, it passes keep (when given) and the query's filters. The docs a
// -word excludes come from the index, so a filter is made once per search,
// not per doc.
func (x *DocIndex) filter(sr *Search, q *textsearch.Query, keep func(*SearchDoc) bool) func(int, *SearchDoc) bool {
	excluded := map[*SearchDoc]bool{}
	for _, stem := range q.ExcludeStems {
		for _, id := range x.Ix.DocsWith(stem) {
			excluded[x.Doc(id)] = true
		}
	}
	filtered, where := q.HasFilters(), q.HasWhere()
	return func(id int, d *SearchDoc) bool {
		return (keep == nil || keep(d)) && !excluded[d] && (!where || sr.AcceptsWhere(q, d)) &&
			(!filtered || q.AcceptsWith(func(p string) bool { return x.hasPhrase(sr, id, d, p) }, d.Tags, d.Date(sr)))
	}
}

// AcceptsWhere: the doc passes the query's is: and in: filters: its kind
// (a task, a note, any other page), its place (PlaceOfDoc) and a task's
// status (open, or done: done or won't do) as the query names them. They only narrow what the asker may see, which is left out
// before (DocHider), so a place of no one's or someone else's never shows
// through them.
func (sr *Search) AcceptsWhere(q *textsearch.Query, d *SearchDoc) bool {
	kind, status := textsearch.KindPage, ""
	switch {
	case d.IsTask():
		kind, status = textsearch.KindTask, textsearch.StatusDone
		if t := d.Task(); t.IsOpen() {
			status = textsearch.StatusOpen
		}
	case sr.IsQuicknote(d.Slug):
		kind = textsearch.KindNote
	}
	return acceptsAt(q, kind, sr.PlaceOfDoc(d).Place, status)
}

// acceptsAt: AcceptsWhere of what is of the kind and status in the place p.
func acceptsAt(q *textsearch.Query, kind string, p place.Place, status string) bool {
	return q.AcceptsWhere(kind, access.PlaceName(p), status)
}

// HiddenDoc: a search result to leave out for rq (nil: Zonewiki, which sees
// all): another user's private task (CanSeeTask), a page HiddenPage hides.
func (sr *Search) HiddenDoc(rq *shared.Req, d *SearchDoc) bool {
	if d.IsTask() {
		return rq != nil && !sr.DocVisible(rq.User, d)
	}
	return sr.HiddenPage(rq, d.Slug) || sr.visitorSkips(rq, d.Slug)
}

// DocHider: HiddenDoc for the docs of one search, asking about each task
// owner once: who sees a task depends on its place alone (CanSeeTask), and
// a group's place asks the settings. Not safe for use by several goroutines.
func (sr *Search) DocHider(rq *shared.Req) func(*SearchDoc) bool {
	byOwner := map[access.Owner]bool{} // a task's owner: hidden
	return func(d *SearchDoc) bool {
		if !d.IsTask() || rq == nil {
			return sr.HiddenDoc(rq, d)
		}
		owner := d.Task().Owner
		hidden, ok := byOwner[owner]
		if !ok {
			hidden = sr.HiddenDoc(rq, d)
			byOwner[owner] = hidden
		}
		return hidden
	}
}

// visitorSkips: search leaves the page slug out for rq, a public wiki's
// visitor: it holds an embed whose words depend on the reader (ForReaders:
// a [[task:…]], code included), and search reads such a page with the
// tasks' titles in their place (pageWords), which a match
// or an excerpt would give away to someone who sees no task. The page
// itself they read, its references naming nothing. Its docs are in no index
// a visitor's search reads (PlaceOfDoc: with the place's tasks), so they
// take no part in a visitor's ranking either; this asks the page as it is
// now, for a result made from a doc of a moment before, and for what
// search's indexes don't answer (Related).
func (sr *Search) visitorSkips(rq *shared.Req, slug string) bool {
	return SeesNoTask(rq) && sr.PageMetaEntryOf(slug).ForReaders
}

// SeesNoTask: rq is a public wiki's visitor's, who sees no task (nil:
// Zonewiki itself, which sees all).
// Open to the doors as a pure function of who asks.
//
//zone:door
func SeesNoTask(rq *shared.Req) bool { return rq != nil && rq.User.Name == store.Visitor }

// TaskStatus: "open", "done" or "won't do".
// Open to the doors as a pure function of a result.
//
//zone:door
func TaskStatus(t *access.Task) string {
	switch {
	case t.IsOpen():
		return "open"
	case t.WontDo:
		return "won't do"
	}
	return "done"
}

// ResultMeta: the small line under a result's title, telling apart
// results whose titles look alike: a page's folder and last edit, and who
// made it when that is known (by, WhoChanged; nil: not), a task's list and
// status ("Tasks · done 2026-05-01"); and the sign it stands beside, of
// the place the result is in (access.PlaceSign; "" for the wiki's). user:
// whose result it is, who sees d.
func (sr *Search) ResultMeta(user access.Asker, d *SearchDoc, names map[string]tasksyntax.ListInfo, by func(slug string, mtime time.Time) string) (meta, sign string) {
	if d.IsTask() {
		t := d.Task()
		status := TaskStatus(&t)
		if status != "open" {
			status += " " + mdtext.RunePrefix(t.ClosedAt, 10)
		}
		where := "Tasks"
		if l := tasksyntax.TaskListRef(&t, names); l != "" {
			where += " › " + l
		}
		// Whose it is, as on its card and its list (no result shows a
		// task of anyone else's).
		return where + " · " + status, access.PlaceSign(sr.OwnerPlace(t.Owner))
	}
	edited := "edited " + sr.LastEdit(d, by)
	dir := ""
	if i := strings.LastIndex(d.Slug, "/"); i >= 0 {
		dir = d.Slug[:i]
	}
	// A user's own private page, or one of a group of theirs (no result
	// shows another's): whose it is, then the folder inside that place:
	// "dev", "dev/specs", "Private/notes".
	p := sr.PlaceOf(d.Slug)
	if dir = sr.FolderLabel(p, dir, user); dir != "" {
		edited = dir + " · " + edited
	}
	return edited, access.PlaceSign(p)
}

// LastEdit: a page result's last change, its day and who made it when by
// knows ("2026-10-02 by anna"), in the browser's results and search_wiki's.
func (sr *Search) LastEdit(d *SearchDoc, by func(slug string, mtime time.Time) string) string {
	day := sr.FmtDate(d.Mtime)
	if by != nil {
		if who := by(d.Slug, d.Mtime); who != "" {
			return day + " " + who
		}
	}
	return day
}

const (
	// SearchLimit: how many results the search modal shows (/api/search's
	// default). Open to the doors as a limit they keep to.
	//
	//zone:door
	SearchLimit = 15
	// SearchPageLimit: how many results the /search page shows ("All results").
	// Open to the doors as a limit they keep to.
	//
	//zone:door
	SearchPageLimit = 50
	// SearchMaxLimit: how many results /api/search gives at most. Open to the
	// doors as a limit they keep to.
	//
	//zone:door
	SearchMaxLimit = 100
	// NotesFilterLimit: how many results the Notes page's filter lists: every
	// match, of most. Open to the doors as a limit they keep to.
	//
	//zone:door
	NotesFilterLimit = 1000
)

// Retrieve: the sections and tasks most relevant to the query, best first.
// The query syntax applies. With under, only sections of pages in that
// folder, with quicknote only of notes; either way no tasks. Only
// pages rq may see (nil: Zonewiki itself, which sees all).
//
//zone:complex 29
func (sr *Search) Retrieve(rq *shared.Req, raw string, limit int, under string, quicknote bool) []*SearchDoc {
	q := textsearch.ParseQuery(raw)
	if strings.TrimSpace(q.RankingText()) == "" {
		return nil
	}
	x := sr.ChunkIndex(rq)
	pagesOnly := under != "" || quicknote
	pageOK := func(slug string) bool {
		return shared.InFolder(slug, under) && (!quicknote || sr.InQuicknote(rq.Who(), slug)) && !sr.HiddenPage(rq, slug) && !sr.visitorSkips(rq, slug)
	}
	hidden := sr.DocHider(rq)
	var keep func(*SearchDoc) bool
	if pagesOnly || rq != nil {
		keep = func(d *SearchDoc) bool {
			return d.IsTask() && !pagesOnly && !hidden(d) || !d.IsTask() && pageOK(d.Slug)
		}
	}
	ranked := sr.Bm25(x, q, fuseDepth, keep)
	if sr.Semantic != nil {
		sr.Semantic.Poke()
		text := q.RankingText()
		bySlug, says, tasks := map[string][]*SearchDoc{}, map[string]bool{}, []*SearchDoc(nil)
		passes := x.filter(sr, q, nil)
		for id, d := range x.All() {
			switch {
			case !passes(id, d):
			case !d.IsTask() && pageOK(d.Slug):
				bySlug[d.Slug], says[d.Slug] = append(bySlug[d.Slug], d), d.TaskRefs
			case d.IsTask() && !pagesOnly && !hidden(d):
				tasks = append(tasks, d)
			}
		}
		// A hit names its section by its key, which a doc works out from
		// its page (SemKey): only for the pages hit.
		var hits, tHits []docScore
		keyed := map[string]map[string]*SearchDoc{}
		for _, h := range sr.Semantic.SearchChunksWhere(text, vectorsFor(says), fuseDepth) {
			byKey := keyed[h.Slug]
			if byKey == nil {
				byKey = map[string]*SearchDoc{}
				for _, d := range bySlug[h.Slug] {
					byKey[d.SemKey(sr)] = d
				}
				keyed[h.Slug] = byKey
			}
			if d := byKey[h.ID]; d != nil {
				hits = append(hits, docScore{d, h.Score})
			}
		}
		if !pagesOnly {
			tHits = sr.TaskHits(text, tasks, fuseDepth)
		}
		if hits != nil || tHits != nil {
			ranked = sr.Hybrid(ranked, firstN(BySimilarity(hits, tHits), fuseDepth), q, x)
		}
	}
	return firstN(capPerPage(sr.phraseFirst(ranked, q, x, keep), sectionsPerPage), limit)
}

// search_wiki's queries, one JSON line each (query-log in the settings file), for turning
// into questions for zonewiki eval (eval.go). In .zone/, so never in git.
// Past QueryLogMax bytes the log moves to queries.1.jsonl (the one before
// is dropped), so it can't grow without end.
var QueryLogMax int64 = 1_000_000

// QueryLogPath: the log of search_wiki's queries, .zone/queries.jsonl,
// written while query-log is on and read by zonewiki eval.
func (sr *Search) QueryLogPath() string { return sr.StatePath("queries.jsonl") }

// ResultTarget: a result as the eval's questions name it, slug#anchor or
// task:<id>.
func (sr *Search) ResultTarget(d *SearchDoc) string {
	if d.IsTask() {
		return "task:" + d.TaskID()
	}
	return d.Slug + d.Anchor(sr)
}

// queryLogEntry: a line of the query log.
type queryLogEntry struct {
	At      string   `json:"at"`
	Q       string   `json:"q"`
	Under   string   `json:"under,omitempty"`
	Results []string `json:"results"`
}

// LogQuery appends a search_wiki query and what it found to the query log.
func (sr *Search) LogQuery(raw, under string, hits []*SearchDoc) {
	if !sr.Settings().QueryLog {
		return
	}
	targets := make([]string, len(hits))
	for i, d := range hits {
		targets[i] = sr.ResultTarget(d)
	}
	entry := queryLogEntry{At: sr.Now().Format("2006-01-02T15:04:05"), Q: raw, Under: under, Results: targets}
	path := sr.QueryLogPath()
	sr.queryLogMu.Lock()
	defer sr.queryLogMu.Unlock()
	err := os.MkdirAll(filepath.Dir(path), 0o777)
	if err == nil {
		if st, e := os.Stat(path); e == nil && st.Size() > QueryLogMax {
			err = os.Rename(path, filepath.Join(filepath.Dir(path), olderQueries))
		}
	}
	var f *os.File
	if err == nil {
		// Owner-only: every user's queries, and what of theirs they found.
		f, err = os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	}
	if err == nil {
		if err = f.Chmod(0o600); err == nil { // a log from before
			_, err = f.WriteString(jsonobj.Text(entry) + "\n")
		}
		if cerr := f.Close(); err == nil {
			err = cerr
		}
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "[queries] could not write %s: %v\n", path, err)
	}
}
