package web

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// pageListOf: the page list /api/pages-list gives user, in sharing mode or
// not: the titles by slug.
func pageListOf(t *testing.T, wk *wiki.Wiki, user string, sharing bool) map[string]string {
	t.Helper()
	req := httptest.NewRequest("GET", "/api/pages-list", nil)
	req.Host = "localhost"
	req.AddCookie(gateSession(t, wk, user))
	if sharing {
		req.AddCookie(&http.Cookie{Name: sharingCookie, Value: "1"})
	}
	w := httptest.NewRecorder()
	web(wk).NewHandler().ServeHTTP(w, req)
	var rows []struct{ Slug, Title string }
	if err := json.Unmarshal(w.Body.Bytes(), &rows); w.Code != http.StatusOK || err != nil {
		t.Fatalf("the page list: %d %.300s (%v)", w.Code, w.Body.String(), err)
	}
	titles := map[string]string{}
	for _, r := range rows {
		titles[r.Slug] = r.Title
	}
	return titles
}

// The page list walks the pages once and asks no store again for each page:
// 200 pages in two spaces cost as many asks as 5. The slack is for what goes
// by the clock (the guides, read again after a second).
func TestPageListAsksNoStorePerPageOnSQLiteToo(t *testing.T) {
	t.Parallel()
	asks := func(n int) int64 {
		pages := map[string]string{}
		for i := range n {
			pages[fmt.Sprintf("%s/p%d", []string{"main", "dev"}[i%2], i)] = fmt.Sprintf("# P%d\n\n[[/main/p0]]\n", i)
		}
		wk := wikitest.New(t, pages)
		wikitest.WithGroups(t, wk, nil, "alice:dev")
		if got := pageListOf(t, wk, "alice", false); got["main/p0"] != "P0" || got["dev/p1"] != "P1" {
			t.Fatalf("the page list lacks a page: %q", got)
		}
		wk.Settle()
		before, walks := wk.Store.StoreAsks.Load(), wk.Access.PageWalks.Load()
		pageListOf(t, wk, "alice", false)
		if w := wk.Access.PageWalks.Load() - walks; w != 1 {
			t.Errorf("%d pages: %d walks for one page list, want 1", n, w)
		}
		return wk.Store.StoreAsks.Load() - before
	}
	if few, many := asks(5), asks(200); few == 0 || many-few >= 50 {
		t.Errorf("the stores were asked %d times for 5 pages, %d for 200; want about as often, and counted", few, many)
	}
}

// Who may find a page is asked after the listing: a user taken out of a
// space while the list is made is shown none of its pages.
func TestPageListLeavesOutASpaceLeftSinceItsListingOnSQLiteToo(t *testing.T) {
	t.Parallel()
	wk, next := wikitest.AfterList(t, map[string]string{"main/a": "# Alpha\n", "dev/b": "# Beta\n"})
	wikitest.WithGroups(t, wk, nil, "alice:dev", "bob:dev")
	if got := pageListOf(t, wk, "alice", false); got["dev/b"] != "Beta" {
		t.Fatalf("before: %q", got)
	}
	did := next(func() { wikitest.WithGroups(t, wk, nil, "alice", "bob:dev") })
	got := pageListOf(t, wk, "alice", false)
	if _, there := got["dev/b"]; !did() || there || got["main/a"] != "Alpha" {
		t.Errorf("alice taken out of dev (%v) once the pages were listed: %q; want main/a, not dev/b", did(), got)
	}
}

// In sharing mode a page's title is the one of now, as its noshare tag is: a
// save that takes the tag and the title away while the list is made shows
// the page by its new title, never by the one that was not for sharing.
func TestPageListInSharingModeTellsNoTitleOfBeforeOnSQLiteToo(t *testing.T) {
	t.Parallel()
	wk, next := wikitest.AfterList(t, map[string]string{"main/a": "# Alpha\n", "main/s": "---\ntags: [noshare]\n---\n# Telling\n"})
	wikitest.WithUsers(t, wk, "alice")
	if got := pageListOf(t, wk, "alice", false); got["main/s"] != "Telling" {
		t.Fatalf("before, not sharing: %q", got)
	}
	if got := pageListOf(t, wk, "alice", true); got["main/a"] != "Alpha" || got["main/s"] != "" {
		t.Fatalf("before, sharing: %q; want main/a without main/s", got)
	}
	text := "# Plain\n"
	did := next(func() { wikitest.LandTexts(t, wk, "alice", "Edit main/s", map[string]*string{"main/s.md": &text}) })
	if got := pageListOf(t, wk, "alice", true); !did() || got["main/s"] != "Plain" {
		t.Errorf("main/s saved for sharing (%v) once the pages were listed: titled %q, want Plain", did(), got["main/s"])
	}
}

// A space whose repository goes while the list is made, after its pages were
// listed, keeps them in this one answer, by their titles.
func TestPageListKeepsTitlesOfASpaceGoneSinceItsListing(t *testing.T) {
	t.Parallel()
	wikitest.OnDiskOnly(t, "a repository per space")
	wk, next := wikitest.AfterList(t, map[string]string{"main/a": "# Alpha\n", "dev/b": "# Beta\n"})
	wikitest.WithGroups(t, wk, nil, "alice:dev")
	storetest.GitOn(t, wk.Store, "dev")
	pageListOf(t, wk, "alice", false)
	did := next(func() {
		git := filepath.Join(wk.Store.Cfg.Data, "dev", ".git")
		if err := os.Rename(git, git+"-away"); err != nil {
			t.Error(err)
		}
		if _, err := wk.Access.PageStore().Stat(t.Context(), "dev/b"); err == nil {
			t.Error("dev answers without its repository")
		}
	})
	if got := pageListOf(t, wk, "alice", false); !did() || got["dev/b"] != "Beta" || got["main/a"] != "Alpha" {
		t.Errorf("dev's repository gone (%v) once the pages were listed: %q; want each page by its title", did(), got)
	}
}
