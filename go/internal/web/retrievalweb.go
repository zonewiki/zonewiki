// Search as the browser shows it (docs/spec/search.md): the search modal's
// route and the /search page (apiSearch, searchPage), a search's results as
// they list them (doSearch), and a page's Related section (relatedSection).
// What a search calls is in retrieval.go.

package web

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/search"
	"zonewiki/internal/shared"
	"zonewiki/internal/tasksyntax"
	"zonewiki/internal/textsearch"
	"zonewiki/internal/wiki"
)

// doSearch: search results for the browser, at most limit. unlinked keeps
// only pages no other page links to (the search modal's "Unlinked only"),
// no tasks; quicknote only notes (Notes page's filter).
//
//zone:complex 27
func (sv *Server) doSearch(rq *shared.Req, raw string, unlinked bool, limit int, quicknote bool) []M {
	results := []M{}
	if strings.TrimSpace(raw) == "" {
		return results
	}
	q := textsearch.ParseQuery(raw)
	text := q.RankingText()         // what excerpts mark: the words, without operators
	sv.wk.Pages.LastCommitsSoon(rq) // who changed the pages last, while the search ranks (WhoChanged)
	var tests []func(*search.SearchDoc) bool
	if unlinked {
		linked := map[string]bool{}
		for slug, n := range sv.wk.Pages.AllBacklinkCounts(rq) {
			if n > 0 {
				linked[slug] = true
			}
		}
		tests = append(tests, func(d *search.SearchDoc) bool { return !d.IsTask() && !linked[d.Slug] })
	}
	if quicknote {
		tests = append(tests, func(d *search.SearchDoc) bool { return !d.IsTask() && sv.wk.Access.InQuicknote(rq.User, d.Slug) })
	}
	hidden := sv.wk.Search.DocHider(rq)
	tests = append(tests, func(d *search.SearchDoc) bool { return !hidden(d) })
	var keep func(*search.SearchDoc) bool
	if tests != nil {
		keep = func(d *search.SearchDoc) bool {
			for _, t := range tests {
				if !t(d) {
					return false
				}
			}
			return true
		}
	}
	docs := sv.wk.Search.RankedDocs(q, sv.wk.Search.SearchIndex(rq), keep, limit)
	slugs := map[string]bool{}
	for _, d := range docs {
		if !d.IsTask() {
			slugs[d.Slug] = true
		}
	}
	sections := sv.wk.Search.BestSections(rq, q, slugs)
	names := sv.wk.Tasks.NamedListsFor(rq)
	var by func(string, time.Time) string
	if len(slugs) > 0 {
		by = sv.wk.Pages.WhoChanged(rq)
	}
	for _, d := range docs {
		var section *search.SearchDoc
		body, ok := d.Body(sv.wk.Search)
		if !ok {
			continue // the page is gone
		}
		excerptOf := body
		if d.IsTask() && rq.Sharing {
			excerptOf = d.TaskTextNaming(names)
		}
		if !d.IsTask() {
			if section = sections[d.Slug]; section != nil {
				sectionBody, _ := section.Body(sv.wk.Search)
				excerptOf = strings.TrimSpace(section.Heading(sv.wk.Search) + "\n" + sectionBody)
			}
		}
		meta, sign := sv.wk.Search.ResultMeta(d, names, by)
		r := M{"slug": d.Slug, "title": d.Title, "excerpt": htmlOf(textsearch.Excerpt(excerptOf, text)),
			"meta": meta, "sign": sign}
		if d.IsTask() {
			r["type"], r["task_id"], r["status"] = "task", d.TaskID(), d.TaskStatus()
			if d.TaskYear(sv.wk.Search) != "" {
				r["year"] = d.TaskYear(sv.wk.Search)
			}
			tab := "open"
			if d.TaskStatus() == "done" {
				tab = "closed"
			}
			t := d.Task()
			list := tasksyntax.TaskListRef(&t, names)
			if list != "" {
				r["list"] = list
			}
			r["href"] = tasksyntax.TaskHref(d.TaskID(), tab, list, d.TaskYear(sv.wk.Search))
		} else {
			href := mdtext.PathURL("page", d.Slug)
			// The page highlights what matched (js/search.js); before the #anchor.
			if words := textsearch.MatchedWords(body, text, 10); len(words) > 0 {
				hl := make([]string, len(words))
				for i, w := range words {
					hl[i] = "hl=" + url.QueryEscape(w)
				}
				href += "?" + strings.Join(hl, "&")
			}
			if section != nil {
				href += section.Anchor(sv.wk.Search)
			}
			r["href"] = href
		}
		results = append(results, r)
	}
	return results
}

// relatedSection: the "Related" section, the pages most similar in
// meaning (RelatedPages) with their titles.
func (sv *Server) relatedSection(rq *shared.Req, slug string, backlinks []wiki.PageRef) *linkSection {
	listed := rq.SlugSet(sv.wk.Shared) // asked only where the request's listing didn't fail (frameLinked)
	if !listed[slug] || sv.wk.Pages.HiddenPage(rq, slug) {
		return nil // a page read but found in no list (the wiki's guide, to who isn't in the main space)
	}
	var related []wiki.PageRef
	for _, r := range sv.wk.Search.RelatedPages(rq, slug, listed, backlinks) {
		related = append(related, wiki.PageRef{Slug: r.ID, Title: sv.wk.Pages.PageMetaEntryOf(r.ID).Title})
	}
	if related == nil {
		return nil
	}
	return &linkSection{ID: "related", Heading: "Related", Links: pageLinks(related)}
}

// searchRefused answers a search that can't be made (Search.PagesListed).
func searchRefused(w http.ResponseWriter, r *http.Request, err error) {
	if !errors.Is(err, search.ErrPartUnread) {
		serverError(w, r, err)
		return
	}
	http.Error(w, wiki.MsgPartUnread.With().String(), http.StatusInternalServerError) // the log has why, once per cause
}

// searched: doSearch, or why it can't be answered (Search.PagesListed),
// never "no results": asked before it, and after it for a part that failed
// since.
func (sv *Server) searched(rq *shared.Req, q string, unlinked bool, limit int, quicknote bool) ([]M, error) {
	if err := sv.wk.Search.PagesListed(rq); err != nil {
		return nil, err
	}
	results := sv.doSearch(rq, q, unlinked, limit, quicknote)
	return results, sv.wk.Search.PagesListed(rq)
}

// apiSearch: the search modal's results (?limit=, ?unlinked=1; ?notes=1:
// notes only, for the Notes page's filter).
func (sv *Server) apiSearch(w http.ResponseWriter, r *http.Request) {
	if !formRead(w, r) {
		return
	}
	args := r.URL.Query()
	q := strings.TrimSpace(args.Get("q"))
	if q == "" {
		writeJSON(w, http.StatusOK, []M{})
		return
	}
	quicknote := args.Get("notes") == "1"
	limit, ok := intArg(args.Get("limit"), args.Has("limit"))
	if !ok {
		limit = search.SearchLimit
	}
	most := search.SearchMaxLimit
	if quicknote {
		most = search.NotesFilterLimit
	}
	rq := sv.newReq(r)
	results, err := sv.searched(rq, q, args.Get("unlinked") == "1", max(1, min(limit, most)), quicknote)
	if err != nil {
		searchRefused(w, r, err)
		return
	}
	// The search dialog's indicator (js/search.js) follows it: indexing → on.
	w.Header().Set("X-Zone-Semantic", sv.wk.Search.SemanticStatus())
	writeJSON(w, http.StatusOK, results)
}

// searchPage: /search, up to SearchPageLimit results (the modal's "All
// results").
func (sv *Server) searchPage(w http.ResponseWriter, r *http.Request) {
	if !formRead(w, r) {
		return
	}
	rq := sv.newReq(r)
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	unlinked := r.URL.Query().Get("unlinked") == "1"
	var results []M
	if q != "" {
		var err error
		if results, err = sv.searched(rq, q, unlinked, search.SearchPageLimit, false); err != nil {
			searchRefused(w, r, err)
			return
		}
	}
	sv.page(w, rq, http.StatusOK, "search.html", "Search: "+q, shell{}, &searchView{Q: q, Results: results,
		Unlinked: unlinked, Limit: search.SearchPageLimit})
}

// searchView: /search (search.html); Results as /api/search answers them.
type searchView struct {
	view
	Q        string
	Results  []M
	Unlinked bool
	Limit    int
}
