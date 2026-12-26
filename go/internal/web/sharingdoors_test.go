package web

import (
	"maps"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/wiki/wikitest"
)

// The doors' probe (spacedDoorsRows) in sharing mode: alice, who sees every
// place, with each named as not for sharing (wikitest.DoorsWikiHushed), so
// no door may tell her of a page (Sharing mode in docs/spec/navigation.md),
// but may of a task, which that setting doesn't hide.

// sharingDoorsAsker: her name in the doors' table.
const sharingDoorsAsker = "sharing"

// sharingDoorsAsks: what the probe asks her: every row at every space.
func sharingDoorsAsks() []wikitest.DoorsAsk {
	var asks []wikitest.DoorsAsk
	for key := range spacedDoorsRows {
		for _, at := range wikitest.DoorsSpaces {
			asks = append(asks, spacedDoorsAsk(key, sharingDoorsAsker, at))
		}
	}
	return asks
}

// sharingDoorsTold: what the answer w to a door asked with asked (path and
// body) tells of the probe's places beyond what was asked: the words only
// their pages hold (texts), the names of their pages (names), and whether
// it holds a word of their tasks or uploads (other).
func sharingDoorsTold(w *httptest.ResponseRecorder, asked string) (texts, names []string, other bool) {
	if plain, err := url.QueryUnescape(asked); err == nil { // a form's or a query's words as the answer has them
		asked += "\n" + plain
	}
	told := func(words ...string) []string {
		return spacedDoorsAnswerOf(w, asked, wikitest.DoorsAim{}, words).Words
	}
	names = told(wikitest.DoorsPage, wikitest.DoorsDraft)
	aims := wikitest.DoorsAims()
	for _, at := range wikitest.DoorsSpaces {
		a := aims[at]
		texts = append(texts, told(a.Leaf)...)
		names = append(names, told(a.Rel, a.Draft)...)
		other = other || len(told(a.Word)) > 0
	}
	return texts, names, other
}

// sharingDoorsShowPages: the doors that, asked the same out of sharing
// mode, show a page's text or name: there the probe has something to hide.
var sharingDoorsShowPages = []string{
	"GET /api/page-preview/{slug...}",
	"GET /api/pages",
	"GET /api/pages-list",
	"GET /api/search",
	"GET /api/uncommitted",
	"GET /changes",
	"GET /changes#all",
	"GET /diff-uncommitted/{slug...}",
	"GET /diff/{rest...}",
	"GET /edit/{slug...}",
	"GET /folder/{path...}",
	"GET /history/{slug...}",
	"GET /page/{slug...}",
	"GET /revision/{rest...}",
	"GET /search",
	"GET /uncommitted",
}

// Every door answers alice in sharing mode as the table has it, and none
// with a page's text or title: no page is for sharing. An answer that
// names a page, or tells a word of a task or an upload, has its why in the
// table. Each door is asked in a wiki of its own, so none finds what
// another deleted, or a space's head at a page another made (GET
// /groups/{group} makes the home). Out of sharing mode the doors of
// sharingDoorsShowPages show her pages, and no other door that reads.
func TestNoDoorTellsAPageInSharingMode(t *testing.T) {
	t.Parallel()
	table, aims := wikitest.ReadDoorsTable(t, spacedDoorsTableJSON), wikitest.DoorsAims()
	for _, key := range slices.Sorted(maps.Keys(spacedDoorsRows)) {
		side := spacedDoorsSideOf(t, wikitest.DoorsWikiHushed(t))
		for _, at := range wikitest.DoorsSpaces {
			w, asked := side.ask(t, key, sharingDoorsAsker, aims[at])
			texts, names, other := sharingDoorsTold(w, asked)
			if len(texts) > 0 {
				t.Errorf("%s at %s in sharing mode shows the text or title of a page not for sharing (%v): ask HiddenPage, or ShownTo", key, at, texts)
			}
			got := spacedDoorsAnswerOf(w, asked, aims[at], nil).String()
			if len(names) > 0 {
				got += wikitest.DoorsTelling + "a page's name"
			}
			if other {
				got += wikitest.DoorsTelling + "a task or an upload"
			}
			table.Holds(t, spacedDoorsAsk(key, sharingDoorsAsker, at), got)
		}
		if !strings.HasPrefix(key, "GET ") {
			continue
		}
		w, asked := side.ask(t, key, "alice", aims["dev"])
		texts, names, _ := sharingDoorsTold(w, asked)
		if shows := len(texts)+len(names) > 0; shows != slices.Contains(sharingDoorsShowPages, key) {
			t.Errorf("%s out of sharing mode shows a page: %v, sharingDoorsShowPages says otherwise", key, shows)
		}
	}
}
