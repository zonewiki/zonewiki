// Search and retrieval (docs/spec/search.md), what a search calls: the
// browser's (its results as a page lists them are retrievalweb.go's) and an
// assistant's (retrieve: sections rather than pages), with what is asked of
// each doc (the query's filters, is: and in:, a phrase) and what an asker
// may see of the results (DocHider, VisitorSkips), a result's line under
// its title and the query log. What is indexed, the docs made from pages and
// tasks, is in searchdocs.go; the index of each place's docs, and which a
// search reads, in searchindex.go; how the rankings, by words and by
// meaning (go/internal/semantic), become one list in searchrank.go.

package wiki

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/store"
	"zonewiki/internal/tasksyntax"
	"zonewiki/internal/textsearch"
)

// DocVisible: user may see the search doc d (a page's, or a task's).
func (wk *Wiki) DocVisible(user access.Asker, d *SearchDoc) bool {
	if d.IsTask() {
		return wk.CanSeeTask(user, d.Task)
	}
	return wk.CanSee(user, d.Slug)
}

// hasPhrase: d, number id in x (-1: not known), has the phrase in its text
// squashed: the copy in the index file when there is one, else its own.
func (x *DocIndex) hasPhrase(wk *Wiki, id int, d *SearchDoc, phrase string) bool {
	if has, known := x.Ix.TextHas(id, phrase); known {
		return has
	}
	return d.HasPhrase(wk, phrase)
}

// filter: whether a doc (with its number in x; -1: not known) takes part in
// a search, it passes keep (when given) and the query's filters. The docs a
// -word excludes come from the index, so a filter is made once per search,
// not per doc.
func (x *DocIndex) filter(wk *Wiki, q *textsearch.Query, keep func(*SearchDoc) bool) func(int, *SearchDoc) bool {
	excluded := map[*SearchDoc]bool{}
	for _, stem := range q.ExcludeStems {
		for _, id := range x.Ix.DocsWith(stem) {
			excluded[x.Doc(id)] = true
		}
	}
	filtered, where := q.HasFilters(), q.HasWhere()
	return func(id int, d *SearchDoc) bool {
		return (keep == nil || keep(d)) && !excluded[d] && (!where || wk.AcceptsWhere(q, d)) &&
			(!filtered || q.AcceptsWith(func(p string) bool { return x.hasPhrase(wk, id, d, p) }, d.Tags, d.Date(wk)))
	}
}

// AcceptsWhere: the doc passes the query's is: and in: filters: its kind
// (a task, a note, any other page), its place (PlaceOfDoc) and a task's
// status (open, or done: done or won't do) as the query names them. They only narrow what the asker may see, which is left out
// before (DocHider), so a place of no one's or someone else's never shows
// through them.
func (wk *Wiki) AcceptsWhere(q *textsearch.Query, d *SearchDoc) bool {
	kind, status := textsearch.KindPage, ""
	switch {
	case d.IsTask():
		kind, status = textsearch.KindTask, textsearch.StatusDone
		if d.Task.IsOpen() {
			status = textsearch.StatusOpen
		}
	case wk.IsQuicknote(d.Slug):
		kind = textsearch.KindNote
	}
	return q.AcceptsWhere(kind, access.PlaceName(wk.PlaceOfDoc(d).Place), status)
}

// HiddenDoc: a search result to leave out for rq (nil: Zonewiki, which sees
// all): another user's private task (CanSeeTask), a page HiddenPage hides.
func (wk *Wiki) HiddenDoc(rq *Req, d *SearchDoc) bool {
	if d.IsTask() {
		return rq != nil && !wk.CanSeeTask(rq.User, d.Task)
	}
	return wk.HiddenPage(rq, d.Slug) || wk.VisitorSkips(rq, d.Slug)
}

// DocHider: HiddenDoc for the docs of one search, asking about each task
// owner once: who sees a task depends on its place alone (CanSeeTask), and
// a group's place asks the settings. Not safe for use by several goroutines.
func (wk *Wiki) DocHider(rq *Req) func(*SearchDoc) bool {
	byOwner := map[access.Owner]bool{} // a task's owner: hidden
	return func(d *SearchDoc) bool {
		if !d.IsTask() || rq == nil {
			return wk.HiddenDoc(rq, d)
		}
		hidden, ok := byOwner[d.Task.Owner]
		if !ok {
			hidden = wk.HiddenDoc(rq, d)
			byOwner[d.Task.Owner] = hidden
		}
		return hidden
	}
}

// VisitorSkips: search leaves the page slug out for rq, a public wiki's
// visitor: it refers to tasks ([[task:…]]), and search reads such a page
// with the tasks' titles in their place (taskRefsAsTitles), which a match
// or an excerpt would give away to someone who sees no task. The page
// itself they read, its references naming nothing. Its docs are in no index
// a visitor's search reads (PlaceOfDoc: with the place's tasks), so they
// take no part in a visitor's ranking either; this asks the page as it is
// now, for a result made from a doc of a moment before, and for what
// search's indexes don't answer (Related).
func (wk *Wiki) VisitorSkips(rq *Req, slug string) bool {
	return SeesNoTask(rq) && wk.pageMetaEntryOf(wk.SafePath(slug), slug).TaskRefs
}

// SeesNoTask: rq is a public wiki's visitor's, who sees no task (nil:
// Zonewiki itself, which sees all).
func SeesNoTask(rq *Req) bool { return rq != nil && rq.User.Name == store.Visitor }

// TaskStatus: "open", "done" or "won't do".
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
// status ("Tasks · done 2026-05-01").
func (wk *Wiki) ResultMeta(d *SearchDoc, names map[string]ListInfo, by func(slug string, mtime time.Time) string) string {
	if d.IsTask() {
		status := TaskStatus(d.Task)
		if status != "open" {
			status += " " + mdtext.RunePrefix(d.Task.ClosedAt, 10)
		}
		// Whose it is, as on its card and its list: 🔒 the user's own, 👥 a
		// group's (no result shows a task of anyone else's).
		where := "Tasks"
		if l := tasksyntax.TaskListRef(d.Task, names); l != "" {
			where += " › " + l
		}
		if icon := access.PlaceIcon(wk.OwnerPlace(d.Task.Owner)); icon != "" {
			where = icon + " " + where
		}
		return where + " · " + status
	}
	edited := "edited " + wk.LastEdit(d, by)
	dir := ""
	if i := strings.LastIndex(d.Slug, "/"); i >= 0 {
		dir = d.Slug[:i]
	}
	// A user's own private page, or one of a group of theirs (no result
	// shows another's): its sign and whose it is, then the folder inside
	// that place: "👥 dev", "👥 dev/specs", "🔒 Private/notes".
	dir = wk.FolderLabel(wk.PlaceOf(d.Slug), dir)
	if dir != "" {
		return dir + " · " + edited
	}
	return edited
}

// LastEdit: a page result's last change, its day and who made it when by
// knows ("2026-10-02 by anna"), in the browser's results and search_wiki's.
func (wk *Wiki) LastEdit(d *SearchDoc, by func(slug string, mtime time.Time) string) string {
	day := wk.FmtDate(d.Mtime)
	if by != nil {
		if who := by(d.Slug, d.Mtime); who != "" {
			return day + " " + who
		}
	}
	return day
}

const (
	SearchLimit      = 15   // results in the search modal (/api/search default)
	SearchPageLimit  = 50   // results on the /search page ("All results")
	SearchMaxLimit   = 100  //
	NotesFilterLimit = 1000 // Notes page's filter lists every match
)

// InFolder: slug is the page folder or below it (case ignored).
func InFolder(slug, folder string) bool {
	if folder == "" {
		return true
	}
	slug, folder = strings.ToLower(slug), strings.ToLower(folder)
	return slug == folder || strings.HasPrefix(slug, folder+"/")
}

// Retrieve: the sections and tasks most relevant to the query, best first.
// The query syntax applies. With under, only sections of pages in that
// folder, with quicknote only of notes; either way no tasks. Only
// pages rq may see (nil: Zonewiki itself, which sees all).
func (wk *Wiki) Retrieve(rq *Req, raw string, limit int, under string, quicknote bool) []*SearchDoc {
	q := textsearch.ParseQuery(raw)
	if strings.TrimSpace(q.RankingText()) == "" {
		return nil
	}
	x := wk.ChunkIndex(rq)
	pagesOnly := under != "" || quicknote
	pageOK := func(slug string) bool {
		return InFolder(slug, under) && (!quicknote || wk.InQuicknote(rq.Who(), slug)) && !wk.HiddenPage(rq, slug) && !wk.VisitorSkips(rq, slug)
	}
	hidden := wk.DocHider(rq)
	var keep func(*SearchDoc) bool
	if pagesOnly || rq != nil && wk.Settings().Users != nil {
		keep = func(d *SearchDoc) bool {
			return d.IsTask() && !pagesOnly && !hidden(d) || !d.IsTask() && pageOK(d.Slug)
		}
	}
	ranked := wk.Bm25(x, q, fuseDepth, keep)
	if wk.Semantic != nil {
		wk.Semantic.Poke()
		text := q.RankingText()
		bySlug, says, tasks := map[string][]*SearchDoc{}, map[string]bool{}, map[string]*SearchDoc{}
		passes := x.filter(wk, q, nil)
		for id, d := range x.All() {
			switch {
			case !passes(id, d):
			case !d.IsTask() && pageOK(d.Slug):
				bySlug[d.Slug], says[d.Slug] = append(bySlug[d.Slug], d), d.TaskRefs
			case d.IsTask() && !pagesOnly && !hidden(d):
				tasks[d.TaskID()] = d
			}
		}
		// A hit names its section by its key, which a doc works out from
		// its page (SemKey): only for the pages hit.
		var hits, tHits []docScore
		keyed := map[string]map[string]*SearchDoc{}
		for _, h := range wk.Semantic.SearchChunksWhere(text, vectorsFor(says), fuseDepth) {
			byKey := keyed[h.Slug]
			if byKey == nil {
				byKey = map[string]*SearchDoc{}
				for _, d := range bySlug[h.Slug] {
					byKey[d.SemKey(wk)] = d
				}
				keyed[h.Slug] = byKey
			}
			if d := byKey[h.ID]; d != nil {
				hits = append(hits, docScore{d, h.Score})
			}
		}
		if !pagesOnly {
			tHits = wk.TaskHits(text, tasks, fuseDepth)
		}
		if hits != nil || tHits != nil {
			ranked = wk.Hybrid(ranked, firstN(BySimilarity(hits, tHits), fuseDepth), q, x)
		}
	}
	return firstN(capPerPage(wk.phraseFirst(ranked, q, x, keep), sectionsPerPage), limit)
}

// search_wiki's queries, one JSON line each (query-log in the settings file), for turning
// into questions for zonewiki eval (eval.go). In .zone/, so never in git.
// Past QueryLogMax bytes the log moves to queries.1.jsonl (the one before
// is dropped), so it can't grow without end.
var QueryLogMax int64 = 1_000_000

// QueryLogPath: the log of search_wiki's queries, .zone/queries.jsonl,
// written while query-log is on and read by zonewiki eval.
func (wk *Wiki) QueryLogPath() string { return wk.StatePath("queries.jsonl") }

// ResultTarget: a result as the eval's questions name it, slug#anchor or
// task:<id>.
func (wk *Wiki) ResultTarget(d *SearchDoc) string {
	if d.IsTask() {
		return "task:" + d.TaskID()
	}
	return d.Slug + d.Anchor(wk)
}

// queryLogEntry: a line of the query log.
type queryLogEntry struct {
	At      string   `json:"at"`
	Q       string   `json:"q"`
	Under   string   `json:"under,omitempty"`
	Results []string `json:"results"`
}

// LogQuery appends a search_wiki query and what it found to the query log.
func (wk *Wiki) LogQuery(raw, under string, hits []*SearchDoc) {
	if !wk.Settings().QueryLog {
		return
	}
	targets := make([]string, len(hits))
	for i, d := range hits {
		targets[i] = wk.ResultTarget(d)
	}
	entry := queryLogEntry{At: wk.Now().Format("2006-01-02T15:04:05"), Q: raw, Under: under, Results: targets}
	path := wk.QueryLogPath()
	wk.queryLogMu.Lock()
	defer wk.queryLogMu.Unlock()
	err := os.MkdirAll(filepath.Dir(path), 0o777)
	if err == nil {
		if st, e := os.Stat(path); e == nil && st.Size() > QueryLogMax {
			err = os.Rename(path, filepath.Join(filepath.Dir(path), "queries.1.jsonl"))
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
