package web

import (
	"net/http"
	"strings"
	"testing"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// A space alice isn't in that can't be listed, dev, takes nothing away
// from what she opens: a page with its backlinks, a list with its own, the
// editor's page names and another space's folder, dev named in none. Bob, who is in it, is
// answered an error where the answer would miss dev's pages unsaid; a page
// says so in place of its backlinks, and main's folder is his all the same.
// He is offered dev to move main/m to in a store that keeps the wiki whole
// (a damaged row says nothing of who writes there), not on git, where
// dev's folder is shut.
// The New page form asked for in dev is refused to him where dev's pages can't
// be told, never offered for the main space, and to alice as in a space that isn't there.
// Which lists there are rests on dev's lists, not its pages: a name no
// list has is an error for bob while those can't be read.
func TestPagesOpenPastAnUnlistedSpaceOnSQLiteToo(t *testing.T) {
	t.Parallel()
	unlisted := func(shut func(wk *wiki.Wiki)) *wiki.Wiki {
		wk := wikitest.New(t, map[string]string{"main/m": "# M\n\n[[n]]\n", "main/n": "# Linking\n\n[[m]] [[tasks: list=mine]]\n"})
		wikitest.WithGroups(t, wk, nil, "alice", "bob:dev")
		a, b, lists := "# A\n", "# B\n", `{"lists": [{"name": "team"}]}`+"\n"
		wikitest.LandTexts(t, wk, "bob", "Add dev's pages", map[string]*string{"dev/a.md": &a, "dev/b.md": &b, "dev/_tasks/lists.json": &lists})
		shut(wk)
		return wk
	}
	pages := unlisted(func(wk *wiki.Wiki) { wikitest.Unlisted(t, wk, "dev", "dev/b") })
	lists := unlisted(func(wk *wiki.Wiki) { wikitest.TasksUnread(t, wk, "dev", "lists.json") })
	for _, c := range []struct {
		wk          *wiki.Wiki
		who, target string
		code        int
		has         string
	}{
		{pages, "alice", "/page/main/m", http.StatusOK, "Linking"},
		{pages, "alice", "/tasks?list=shared", http.StatusNotFound, "There is no list"},
		{pages, "alice", "/api/pages", http.StatusOK, `"main/n"`},
		{pages, "alice", "/api/pages-list", http.StatusOK, `"main/n"`},
		{pages, "alice", "/folder/main", http.StatusOK, "Linking"},
		{pages, "bob", "/page/main/m", http.StatusOK, linksUnreadLine},
		{lists, "alice", "/tasks?list=shared", http.StatusNotFound, "There is no list"},
		{lists, "bob", "/tasks?list=shared", http.StatusInternalServerError, ""},
		{pages, "bob", "/api/pages", http.StatusInternalServerError, ""},
		{pages, "bob", "/api/pages-list", http.StatusInternalServerError, ""},
		{pages, "bob", "/folder/main", http.StatusOK, "Linking"},
		{pages, "alice", "/new?in=dev", http.StatusNotFound, "No such page"},
		{pages, "bob", "/new?in=main", http.StatusOK, `name="in" value="main"`},
		{pages, "bob", "/new?in=dev/nosuch", http.StatusInternalServerError, "couldn't be read"},
	} {
		w := team15aGet(t, c.wk, c.who, c.target)
		names := func(s string) bool { return strings.Contains(w.Body.String(), s) }
		if w.Code != c.code || !names(c.has) || names("dev/a") || names("dev/b") || c.who == "alice" && names("dev/") {
			t.Errorf("%s, %s: %d %.300s; want %d with %q", c.who, c.target, w.Code, w.Body.String(), c.code, c.has)
		}
	}
	// In dev the form stays where dev/a is still listed, before the damaged row.
	form := team15aGet(t, pages, "bob", "/new?in=dev")
	if in := strings.Contains(form.Body.String(), `name="in" value="dev"`); in != storetest.KeptWhole() || !in && form.Code != http.StatusInternalServerError {
		t.Errorf("bob's new page in dev: %d, in dev %v", form.Code, in)
	}
	if offered := strings.Contains(team15aGet(t, pages, "bob", "/page/main/m").Body.String(), "dev/m"); offered != storetest.KeptWhole() {
		t.Errorf("bob is offered dev for main/m: %v", offered)
	}
}
