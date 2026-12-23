// Search as the browser shows it (docs/spec/search.md): a search's
// results as the search modal and the /search page list them (doSearch),
// and a page's Related section (relatedSection). What a search calls is in
// retrieval.go.

package web

import (
	"maps"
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
			list := tasksyntax.TaskListRef(d.Task, names)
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
// meaning (semantic search only). Pages already linked either way are left
// out; the point is connections you haven't written down.
func (sv *Server) relatedSection(rq *shared.Req, slug, path string, backlinks []wiki.PageRef) *linkSection {
	// A page with [[task:…]] has its tasks' titles in its vector
	// (SemanticText): to a visitor, who sees no task, it is related to
	// nothing and nothing to it (VisitorSkips), or what is next to what would
	// tell of a title.
	if sv.wk.Search.Semantic == nil || sv.wk.Search.VisitorSkips(rq, slug) {
		return nil
	}
	sv.wk.Search.Semantic.Poke()
	// And a page's vector may be of an earlier text than the page's now, so
	// the vectors are asked too: none of a text that says tasks' titles is
	// compared for a visitor, whatever the page says now.
	plain := search.SeesNoTask(rq)
	files := map[string]string{}
	known := map[string]bool{}
	for _, p := range rq.PageFiles(sv.wk.Shared) { // asked only where the request's listing didn't fail (frameLinked)
		if !sv.wk.Pages.HiddenPage(rq, p.Slug) && !sv.wk.Search.VisitorSkips(rq, p.Slug) { // before the top five, so they are five the user may see
			files[p.Slug], known[p.Slug] = p.Path, true
		}
	}
	_, exclude := sv.wk.Pages.PageMeta(path, slug)
	exclude = maps.Clone(exclude)
	for _, b := range backlinks {
		exclude[b.Slug] = true
	}
	var related []wiki.PageRef
	for _, r := range sv.wk.Search.Semantic.RelatedWhere(slug, func(other string, tasks bool) bool { return known[other] && !(plain && tasks) }, exclude, 5) {
		title, _ := sv.wk.Pages.PageMeta(files[r.ID], r.ID)
		related = append(related, wiki.PageRef{Slug: r.ID, Title: title})
	}
	if related == nil {
		return nil
	}
	return &linkSection{ID: "related", Heading: "Related", Links: pageLinks(related)}
}
