// Search and retrieval (docs/spec/search.md), what a search calls: the
// browser's (its results as a page lists them are retrievalweb.go's) and an
// assistant's (retrieve: sections rather than pages), with what is asked of
// each doc (the query's filters, is: and in:, a phrase) and what an asker
// may see of the results (docHider, visitorSkips), a result's line under
// its title and the query log. What is indexed, the docs made from pages and
// tasks, is in searchdocs.go; the index of each place's docs, and which a
// search reads, in searchindex.go; how the rankings, by words and by
// meaning (go/internal/semantic), become one list in searchrank.go.
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/textsearch"
)

// docVisible: user may see the search doc d (a page's, or a task's).
func (wk *Wiki) docVisible(user asker, d *SearchDoc) bool {
	if d.isTask() {
		return wk.canSeeTask(user, d.Task)
	}
	return wk.canSee(user, d.Slug)
}

// hasPhrase: d, number id in x (-1: not known), has the phrase in its text
// squashed: the copy in the index file when there is one, else its own.
func (x *docIndex) hasPhrase(wk *Wiki, id int, d *SearchDoc, phrase string) bool {
	if has, known := x.ix.TextHas(id, phrase); known {
		return has
	}
	return d.hasPhrase(wk, phrase)
}

// filter: whether a doc (with its number in x; -1: not known) takes part in
// a search, it passes keep (when given) and the query's filters. The docs a
// -word excludes come from the index, so a filter is made once per search,
// not per doc.
func (x *docIndex) filter(wk *Wiki, q *textsearch.Query, keep func(*SearchDoc) bool) func(int, *SearchDoc) bool {
	excluded := map[*SearchDoc]bool{}
	for _, stem := range q.ExcludeStems {
		for _, id := range x.ix.DocsWith(stem) {
			excluded[x.doc(id)] = true
		}
	}
	filtered, where := q.HasFilters(), q.HasWhere()
	return func(id int, d *SearchDoc) bool {
		return (keep == nil || keep(d)) && !excluded[d] && (!where || wk.acceptsWhere(q, d)) &&
			(!filtered || q.AcceptsWith(func(p string) bool { return x.hasPhrase(wk, id, d, p) }, d.Tags, d.date(wk)))
	}
}

// acceptsWhere: the doc passes the query's is: and in: filters: its kind
// (a task, a note, any other page), its place (placeOfDoc) and a task's
// status (open, or done: done or won't do) as the query names them. They only narrow what the asker may see, which is left out
// before (docHider), so a place of no one's or someone else's never shows
// through them.
func (wk *Wiki) acceptsWhere(q *textsearch.Query, d *SearchDoc) bool {
	kind, status := textsearch.KindPage, ""
	switch {
	case d.isTask():
		kind, status = textsearch.KindTask, textsearch.StatusDone
		if d.Task.IsOpen() {
			status = textsearch.StatusOpen
		}
	case wk.isQuicknote(d.Slug):
		kind = textsearch.KindNote
	}
	return q.AcceptsWhere(kind, placeName(wk.placeOfDoc(d).place), status)
}

// hiddenDoc: a search result to leave out for rq (nil: Zonewiki, which sees
// all): another user's private task (canSeeTask), a page hiddenPage hides.
func (wk *Wiki) hiddenDoc(rq *Req, d *SearchDoc) bool {
	if d.isTask() {
		return rq != nil && !wk.canSeeTask(rq.user, d.Task)
	}
	return wk.hiddenPage(rq, d.Slug) || wk.visitorSkips(rq, d.Slug)
}

// docHider: hiddenDoc for the docs of one search, asking about each task
// owner once: who sees a task depends on its place alone (canSeeTask), and
// a group's place asks the settings. Not safe for use by several goroutines.
func (wk *Wiki) docHider(rq *Req) func(*SearchDoc) bool {
	byOwner := map[Owner]bool{} // a task's owner: hidden
	return func(d *SearchDoc) bool {
		if !d.isTask() || rq == nil {
			return wk.hiddenDoc(rq, d)
		}
		hidden, ok := byOwner[d.Task.Owner]
		if !ok {
			hidden = wk.hiddenDoc(rq, d)
			byOwner[d.Task.Owner] = hidden
		}
		return hidden
	}
}

// visitorSkips: search leaves the page slug out for rq, a public wiki's
// visitor: it refers to tasks ([[task:…]]), and search reads such a page
// with the tasks' titles in their place (taskRefsAsTitles), which a match
// or an excerpt would give away to someone who sees no task. The page
// itself they read, its references naming nothing. Its docs are in no index
// a visitor's search reads (placeOfDoc: with the place's tasks), so they
// take no part in a visitor's ranking either; this asks the page as it is
// now, for a result made from a doc of a moment before, and for what
// search's indexes don't answer (Related).
func (wk *Wiki) visitorSkips(rq *Req, slug string) bool {
	return seesNoTask(rq) && wk.pageMetaEntryOf(wk.safePath(slug), slug).taskRefs
}

// seesNoTask: rq is a public wiki's visitor's, who sees no task (nil:
// Zonewiki itself, which sees all).
func seesNoTask(rq *Req) bool { return rq != nil && rq.user.Name == visitor }

// taskStatus: "open", "done" or "won't do".
func taskStatus(t *Task) string {
	switch {
	case t.IsOpen():
		return "open"
	case t.WontDo:
		return "won't do"
	}
	return "done"
}

// resultMeta: the small line under a result's title, telling apart
// results whose titles look alike: a page's folder and last edit, and who
// made it when that is known (by, whoChanged; nil: not), a task's list and
// status ("Tasks · done 2026-05-01").
func (wk *Wiki) resultMeta(d *SearchDoc, names map[string]ListInfo, by func(slug string, mtime time.Time) string) string {
	if d.isTask() {
		status := taskStatus(d.Task)
		if status != "open" {
			status += " " + mdtext.RunePrefix(d.Task.ClosedAt, 10)
		}
		// Whose it is, as on its card and its list: 🔒 the user's own, 👥 a
		// group's (no result shows a task of anyone else's).
		where := "Tasks"
		if l := taskList(d.Task, names); l != "" {
			where += " › " + l
		}
		if icon := placeIcon(wk.ownerPlace(d.Task.Owner)); icon != "" {
			where = icon + " " + where
		}
		return where + " · " + status
	}
	edited := "edited " + wk.lastEdit(d, by)
	dir := ""
	if i := strings.LastIndex(d.Slug, "/"); i >= 0 {
		dir = d.Slug[:i]
	}
	// A user's own private page, or one of a group of theirs (no result
	// shows another's): its sign and whose it is, then the folder inside
	// that place: "👥 dev", "👥 dev/specs", "🔒 Private/notes".
	dir = folderLabel(wk.placeOf(d.Slug), dir)
	if dir != "" {
		return dir + " · " + edited
	}
	return edited
}

// lastEdit: a page result's last change, its day and who made it when by
// knows ("2026-10-02 by anna"), in the browser's results and search_wiki's.
func (wk *Wiki) lastEdit(d *SearchDoc, by func(slug string, mtime time.Time) string) string {
	day := wk.fmtDate(d.Mtime)
	if by != nil {
		if who := by(d.Slug, d.Mtime); who != "" {
			return day + " " + who
		}
	}
	return day
}

const (
	searchLimit      = 15   // results in the search modal (/api/search default)
	searchPageLimit  = 50   // results on the /search page ("All results")
	searchMaxLimit   = 100  //
	notesFilterLimit = 1000 // Notes page's filter lists every match
)

// inFolder: slug is the page folder or below it (case ignored).
func inFolder(slug, folder string) bool {
	if folder == "" {
		return true
	}
	slug, folder = strings.ToLower(slug), strings.ToLower(folder)
	return slug == folder || strings.HasPrefix(slug, folder+"/")
}

// retrieve: the sections and tasks most relevant to the query, best first.
// The query syntax applies. With under, only sections of pages in that
// folder, with quicknote only of notes; either way no tasks. Only
// pages rq may see (nil: Zonewiki itself, which sees all).
func (wk *Wiki) retrieve(rq *Req, raw string, limit int, under string, quicknote bool) []*SearchDoc {
	q := textsearch.ParseQuery(raw)
	if strings.TrimSpace(q.RankingText()) == "" {
		return nil
	}
	x := wk.chunkIndex(rq)
	pagesOnly := under != "" || quicknote
	pageOK := func(slug string) bool {
		return inFolder(slug, under) && (!quicknote || wk.inQuicknote(rq.who(), slug)) && !wk.hiddenPage(rq, slug) && !wk.visitorSkips(rq, slug)
	}
	hidden := wk.docHider(rq)
	var keep func(*SearchDoc) bool
	if pagesOnly || rq != nil && wk.settings().Users != nil {
		keep = func(d *SearchDoc) bool {
			return d.isTask() && !pagesOnly && !hidden(d) || !d.isTask() && pageOK(d.Slug)
		}
	}
	ranked := wk.bm25(x, q, fuseDepth, keep)
	if wk.semantic != nil {
		wk.semantic.Poke()
		text := q.RankingText()
		bySlug, says, tasks := map[string][]*SearchDoc{}, map[string]bool{}, map[string]*SearchDoc{}
		passes := x.filter(wk, q, nil)
		for id, d := range x.all() {
			switch {
			case !passes(id, d):
			case !d.isTask() && pageOK(d.Slug):
				bySlug[d.Slug], says[d.Slug] = append(bySlug[d.Slug], d), d.TaskRefs
			case d.isTask() && !pagesOnly && !hidden(d):
				tasks[d.taskID()] = d
			}
		}
		// A hit names its section by its key, which a doc works out from
		// its page (semKey): only for the pages hit.
		var hits, tHits []docScore
		keyed := map[string]map[string]*SearchDoc{}
		for _, h := range wk.semantic.SearchChunksWhere(text, vectorsFor(says), fuseDepth) {
			byKey := keyed[h.Slug]
			if byKey == nil {
				byKey = map[string]*SearchDoc{}
				for _, d := range bySlug[h.Slug] {
					byKey[d.semKey(wk)] = d
				}
				keyed[h.Slug] = byKey
			}
			if d := byKey[h.ID]; d != nil {
				hits = append(hits, docScore{d, h.Score})
			}
		}
		if !pagesOnly {
			tHits = wk.taskHits(text, tasks, fuseDepth)
		}
		if hits != nil || tHits != nil {
			ranked = wk.hybrid(ranked, firstN(bySimilarity(hits, tHits), fuseDepth), q, x)
		}
	}
	return firstN(capPerPage(wk.phraseFirst(ranked, q, x, keep), sectionsPerPage), limit)
}

// search_wiki's queries, one JSON line each (query-log in the settings file), for turning
// into questions for zonewiki eval (eval.go). In .zone/, so never in git.
// Past queryLogMax bytes the log moves to queries.1.jsonl (the one before
// is dropped), so it can't grow without end.
var queryLogMax int64 = 1_000_000

func (wk *Wiki) queryLogPath() string { return wk.statePath("queries.jsonl") }

// resultTarget: a result as the eval's questions name it, slug#anchor or
// task:<id>.
func (wk *Wiki) resultTarget(d *SearchDoc) string {
	if d.isTask() {
		return "task:" + d.taskID()
	}
	return d.Slug + d.anchor(wk)
}

// queryLogEntry: a line of the query log.
type queryLogEntry struct {
	At      string   `json:"at"`
	Q       string   `json:"q"`
	Under   string   `json:"under,omitempty"`
	Results []string `json:"results"`
}

// logQuery appends a search_wiki query and what it found to the query log.
func (wk *Wiki) logQuery(raw, under string, hits []*SearchDoc) {
	if !wk.settings().QueryLog {
		return
	}
	targets := make([]string, len(hits))
	for i, d := range hits {
		targets[i] = wk.resultTarget(d)
	}
	entry := queryLogEntry{At: wk.now().Format("2006-01-02T15:04:05"), Q: raw, Under: under, Results: targets}
	path := wk.queryLogPath()
	wk.queryLogMu.Lock()
	defer wk.queryLogMu.Unlock()
	err := os.MkdirAll(filepath.Dir(path), 0o777)
	if err == nil {
		if st, e := os.Stat(path); e == nil && st.Size() > queryLogMax {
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
