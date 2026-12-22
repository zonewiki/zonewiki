package web

import (
	"net/http"
	"strings"
	"testing"
	"zonewiki/internal/wiki/wikitest"
)

// A space alice isn't in that can't be listed, dev, takes nothing away
// from what she opens: a page with its backlinks, a list with its own, the
// editor's page names and another space's folder. Bob, who is in it, is
// answered an error where the answer would miss dev's pages unsaid; a page
// says so in place of its backlinks, and main's folder is his all the same.
func TestPagesOpenPastAnUnlistedSpace(t *testing.T) {
	wk := wikitest.New(t, map[string]string{"main/m": "# M\n\n[[n]]\n", "main/n": "# Linking\n\n[[m]] [[tasks: list=mine]]\n"})
	wikitest.WithGroups(t, wk, nil, "alice", "bob:dev")
	a, b := "# A\n", "# B\n"
	wikitest.LandTexts(t, wk, "bob", "Add dev's pages", map[string]*string{"dev/a.md": &a, "dev/b.md": &b})
	wikitest.Unlisted(t, wk, "dev", "dev/b")
	for _, c := range []struct {
		who, target string
		code        int
		has         string
	}{
		{"alice", "/page/main/m", http.StatusOK, "Linking"},
		{"alice", "/tasks?list=shared", http.StatusNotFound, "There is no list"},
		{"alice", "/api/pages", http.StatusOK, `"main/n"`},
		{"alice", "/folder/main", http.StatusOK, "Linking"},
		{"bob", "/page/main/m", http.StatusOK, linksUnreadLine},
		{"bob", "/tasks?list=shared", http.StatusInternalServerError, ""},
		{"bob", "/api/pages", http.StatusInternalServerError, ""},
		{"bob", "/folder/main", http.StatusOK, "Linking"},
	} {
		w := team15aGet(t, wk, c.who, c.target)
		if w.Code != c.code || !strings.Contains(w.Body.String(), c.has) || strings.Contains(w.Body.String(), "dev/") {
			t.Errorf("%s, %s: %d %.300s; want %d with %q", c.who, c.target, w.Code, w.Body.String(), c.code, c.has)
		}
	}
}
