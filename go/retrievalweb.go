// Search as the browser shows it (docs/spec/search.md): a search's
// results as the search modal and the /search page list them (doSearch),
// and a page's Related section (relatedSection). What a search calls is in
// retrieval.go.
package main

import (
	"maps"
	"net/url"
	"strings"
	"time"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/textsearch"
)

// doSearch: search results for the browser, at most limit. unlinked keeps
// only pages no other page links to (the search modal's "Unlinked only"),
// no tasks; quicknote only notes (Notes page's filter).
func (sv *server) doSearch(rq *Req, raw string, unlinked bool, limit int, quicknote bool) []M {
	results := []M{}
	if strings.TrimSpace(raw) == "" {
		return results
	}
	q := textsearch.ParseQuery(raw)
	text := q.RankingText()   // what excerpts mark: the words, without operators
	sv.wk.lastCommitsSoon(rq) // who changed the pages last, while the search ranks (whoChanged)
	var tests []func(*SearchDoc) bool
	if unlinked {
		linked := map[string]bool{}
		for slug, n := range sv.wk.allBacklinkCounts(rq) {
			if n > 0 {
				linked[slug] = true
			}
		}
		tests = append(tests, func(d *SearchDoc) bool { return !d.isTask() && !linked[d.Slug] })
	}
	if quicknote {
		tests = append(tests, func(d *SearchDoc) bool { return !d.isTask() && sv.wk.inQuicknote(rq.user, d.Slug) })
	}
	if rq.sharing || sv.wk.settings().Users != nil {
		hidden := sv.wk.docHider(rq)
		tests = append(tests, func(d *SearchDoc) bool { return !hidden(d) })
	}
	var keep func(*SearchDoc) bool
	if tests != nil {
		keep = func(d *SearchDoc) bool {
			for _, t := range tests {
				if !t(d) {
					return false
				}
			}
			return true
		}
	}
	docs := sv.wk.rankedDocs(q, sv.wk.searchIndex(rq), keep, limit)
	slugs := map[string]bool{}
	for _, d := range docs {
		if !d.isTask() {
			slugs[d.Slug] = true
		}
	}
	sections := sv.wk.bestSections(rq, q, slugs)
	names := rq.taskLists(sv.wk)
	var by func(string, time.Time) string
	if len(slugs) > 0 {
		by = sv.wk.whoChanged(rq)
	}
	for _, d := range docs {
		var section *SearchDoc
		body, ok := d.body(sv.wk)
		if !ok {
			continue // the page is gone
		}
		excerptOf := body
		if !d.isTask() {
			if section = sections[d.Slug]; section != nil {
				sectionBody, _ := section.body(sv.wk)
				excerptOf = strings.TrimSpace(section.heading(sv.wk) + "\n" + sectionBody)
			}
		}
		r := M{"slug": d.Slug, "title": d.Title, "excerpt": htmlOf(textsearch.Excerpt(excerptOf, text)),
			"meta": sv.wk.resultMeta(d, names, by)}
		if d.isTask() {
			r["type"], r["task_id"], r["status"] = "task", d.taskID(), d.taskStatus()
			if d.taskYear(sv.wk) != "" {
				r["year"] = d.taskYear(sv.wk)
			}
			tab := "open"
			if d.taskStatus() == "done" {
				tab = "closed"
			}
			list := taskList(d.Task, names)
			if list != "" {
				r["list"] = list
			}
			r["href"] = taskHref(d.taskID(), tab, list, d.taskYear(sv.wk))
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
				href += section.anchor(sv.wk)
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
func (sv *server) relatedSection(rq *Req, slug, path string, backlinks []PageRef) *linkSection {
	// A page with [[task:…]] has its tasks' titles in its vector
	// (semanticText): to a visitor, who sees no task, it is related to
	// nothing and nothing to it (visitorSkips), or what is next to what would
	// tell of a title.
	if sv.wk.semantic == nil || sv.wk.visitorSkips(rq, slug) {
		return nil
	}
	sv.wk.semantic.poke()
	// And a page's vector may be of an earlier text than the page's now, so
	// the vectors are asked too: none of a text that says tasks' titles is
	// compared for a visitor, whatever the page says now.
	plain := seesNoTask(rq)
	files := map[string]string{}
	known := map[string]bool{}
	for _, p := range sv.wk.iterPages() {
		if !sv.wk.hiddenPage(rq, p.Slug) && !sv.wk.visitorSkips(rq, p.Slug) { // before the top five, so they are five the user may see
			files[p.Slug], known[p.Slug] = p.Path, true
		}
	}
	_, exclude := sv.wk.pageMeta(path, slug)
	exclude = maps.Clone(exclude)
	for _, b := range backlinks {
		exclude[b.Slug] = true
	}
	var related []PageRef
	for _, r := range sv.wk.semantic.relatedWhere(slug, func(other string, tasks bool) bool { return known[other] && !(plain && tasks) }, exclude, 5) {
		title, _ := sv.wk.pageMeta(files[r.ID], r.ID)
		related = append(related, PageRef{Slug: r.ID, Title: title})
	}
	if related == nil {
		return nil
	}
	return &linkSection{ID: "related", Heading: "Related", Links: pageLinks(related)}
}
