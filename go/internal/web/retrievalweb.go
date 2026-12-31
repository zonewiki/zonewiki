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

// doSearch: search results for the browser, at most limit. links, the counts
// of the links to each page (AllBacklinkCounts), keeps only pages no other
// page links to (the search modal's "Unlinked only"), no tasks; nil: any.
// quicknote keeps only notes (Notes page's filter).
func (sv *Server) doSearch(rq *shared.Req, raw string, links map[string]int, limit int, quicknote bool) []M {
	results := []M{}
	if strings.TrimSpace(raw) == "" {
		return results
	}
	q := textsearch.ParseQuery(raw)
	text := q.RankingText()         // what excerpts mark: the words, without operators
	sv.wk.Pages.LastCommitsSoon(rq) // who changed the pages last, while the search ranks (WhoChanged)
	keep := sv.docsToFind(rq, links, quicknote)
	docs := sv.wk.Search.RankedDocs(q, sv.wk.Search.SearchIndex(rq), keep, limit)
	slugs := map[string]bool{}
	for _, d := range docs {
		if !d.IsTask() {
			slugs[d.Slug] = true
		}
	}
	sections := sv.wk.Search.BestSections(rq, q, slugs)
	lists, names := sv.wk.Tasks.TaskListsFor(rq), sv.wk.Tasks.TaskNames(rq.Who())
	var by func(string, time.Time) string
	if len(slugs) > 0 {
		by = sv.wk.Pages.WhoChanged(rq)
	}
	for _, d := range docs {
		body, ok := d.Body(sv.wk.Search)
		if !ok {
			continue // the page is gone
		}
		var r M
		if d.IsTask() {
			r = sv.taskResult(d, body, text, lists, names)
		} else {
			r = sv.pageResult(d, sections[d.Slug], body, text)
		}
		r["slug"], r["title"] = d.Slug, d.Title
		r["meta"], r["sign"] = sv.wk.Search.ResultMeta(rq.Who(), d, lists, by)
		results = append(results, r)
	}
	return results
}

// docsToFind: which docs a search of rq's user finds: none hidden from
// them (DocHider), and of the rest what doSearch's links and quicknote
// say.
func (sv *Server) docsToFind(rq *shared.Req, links map[string]int, quicknote bool) func(*search.SearchDoc) bool {
	hidden := sv.wk.Search.DocHider(rq)
	return func(d *search.SearchDoc) bool {
		if links != nil && (d.IsTask() || links[d.Slug] > 0) {
			return false
		}
		if quicknote && (d.IsTask() || !sv.wk.Access.InQuicknote(rq.User, d.Slug)) {
			return false
		}
		return !hidden(d)
	}
}

// taskResult: what doSearch's result for the task d says that a page's
// doesn't, its text body's excerpt around the words of text, and the link
// that opens it, by what the asker calls it (names), in its tab, its list (of
// lists, those the asker sees) and, one of an earlier year, its year.
func (sv *Server) taskResult(d *search.SearchDoc, body, text string, lists map[string]wiki.ListInfo, names wiki.TaskNames) M {
	t := d.Task()
	tab, list, year := "open", tasksyntax.TaskListRef(&t, lists), d.TaskYear(sv.wk.Search)
	if d.TaskStatus() == "done" {
		tab = "closed"
	}
	r := M{"excerpt": htmlOf(textsearch.Excerpt(body, text)), "type": "task", "task_id": d.TaskID(), "status": d.TaskStatus(),
		"href": tasksyntax.TaskHref(names.Of(&t), tab, list, year)}
	if list != "" {
		r["list"] = list
	}
	if year != "" {
		r["year"] = year
	}
	return r
}

// pageResult: the excerpt and the link of doSearch's result for the page d,
// whose text is body: of its section that matches text best, nil for none
// (BestSections). The page highlights what matched (hl=, js/search.js).
func (sv *Server) pageResult(d, section *search.SearchDoc, body, text string) M {
	excerptOf, anchor := body, ""
	if section != nil {
		sectionBody, _ := section.Body(sv.wk.Search)
		excerptOf = strings.TrimSpace(section.Heading(sv.wk.Search) + "\n" + sectionBody)
		anchor = section.Anchor(sv.wk.Search)
	}
	href := mdtext.PathURL("page", d.Slug)
	if words := textsearch.MatchedWords(body, text, 10); len(words) > 0 {
		hl := make([]string, len(words))
		for i, w := range words {
			hl[i] = "hl=" + url.QueryEscape(w)
		}
		href += "?" + strings.Join(hl, "&") // before the #anchor
	}
	return M{"excerpt": htmlOf(textsearch.Excerpt(excerptOf, text)), "href": href + anchor}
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

// saySearchPart: the header Zone-Search-Part on an answer that may lack
// results its user would find, or links to them, as they couldn't be read
// (part): the dialog
// and the Notes filter say so (js/search.js).
func saySearchPart(w http.ResponseWriter, part bool) {
	if part {
		w.Header().Set("Zone-Search-Part", "1")
	}
}

// searchRefused answers a search that can't be made (Search.PagesListed).
func searchRefused(w http.ResponseWriter, r *http.Request, err error) {
	if !errors.Is(err, search.ErrPartUnread) {
		serverError(w, r, err)
		return
	}
	saySearchPart(w, true)
	http.Error(w, wiki.MsgPartUnread.With().String(), http.StatusInternalServerError) // the log has why, once per cause
}

// searched: doSearch, and whether it may lack something its user would find
// (part, Search.LeftOut: asked once every text shown was read), or, with
// unlinked, find a page that one unread links to (AllBacklinkCounts), or why it
// can't be answered (Search.PagesListed), never "no results": asked before
// it, and after it for a part that failed since.
func (sv *Server) searched(rq *shared.Req, q string, unlinked bool, limit int, quicknote bool) (results []M, part bool, err error) {
	if err := sv.wk.Search.PagesListed(rq); err != nil {
		return nil, false, err
	}
	var links map[string]int
	var linksUnread error
	if unlinked {
		links, linksUnread = sv.wk.Pages.AllBacklinkCounts(rq)
	}
	results = sv.doSearch(rq, q, links, limit, quicknote)
	if err := sv.wk.Search.PagesListed(rq); err != nil {
		return nil, false, err
	}
	asked := textsearch.ParseQuery(q)
	if unlinked { // no tasks were searched
		asked.ExcludeKinds = append(asked.ExcludeKinds, textsearch.KindTask)
	}
	return results, linksUnread != nil || sv.wk.Search.LeftOut(rq, asked, "", quicknote), nil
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
	results, part, err := sv.searched(rq, q, args.Get("unlinked") == "1", max(1, min(limit, most)), quicknote)
	if err != nil {
		searchRefused(w, r, err)
		return
	}
	// The search dialog's indicator (js/search.js) follows it: indexing → on.
	w.Header().Set("X-Zone-Semantic", sv.wk.Search.SemanticStatus())
	saySearchPart(w, part)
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
	var part bool
	if q != "" {
		var err error
		if results, part, err = sv.searched(rq, q, unlinked, search.SearchPageLimit, false); err != nil {
			searchRefused(w, r, err)
			return
		}
	}
	sv.page(w, rq, http.StatusOK, "search.html", "Search: "+q, shell{}, &searchView{Q: q, Results: results,
		Part: part, Unlinked: unlinked, Limit: search.SearchPageLimit})
}

// searchView: /search (search.html); Results as /api/search answers them,
// Part: they may lack some (searched).
type searchView struct {
	view
	Q        string
	Results  []M
	Part     bool
	Unlinked bool
	Limit    int
}
