package web

import (
	"context"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/shared"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// spaceLinksCreateWiki: alice's diary, in her private space, links to
// [[Garden]], a page there isn't.
func spaceLinksCreateWiki(t *testing.T) (*wiki.Wiki, string) {
	t.Helper()
	wk := wikitest.New(t, map[string]string{layouttest.Own("alice", "diary"): "# Diary\n\nSee [[Garden]].\n"})
	wikitest.WithUsers(t, wk, "alice")
	return wk, filepath.Join(wk.Store.Cfg.Data, layouttest.Own("alice", "diary.md"))
}

// spaceLinksCreateSave: alice's auto-save of spaces/~/alice/garden, made
// from the diary's link.
func spaceLinksCreateSave(wk *wiki.Wiki) *httptest.ResponseRecorder {
	form := url.Values{"content": {"# Garden\n"}, "link_on": {layouttest.Own("alice", "diary")}, "link_slug": {"garden"}}
	r := httptest.NewRequest("POST", "/api/save/spaces/~/alice/garden", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.SetPathValue("slug", layouttest.Own("alice", "garden"))
	w := httptest.NewRecorder()
	sv := web(wk)
	underPagesLock(sv, sv.apiSave)(w, withAsker(r, access.AsUser("alice"), ""))
	return w
}

// The save that makes the page from a missing link points that link at
// it; one racing it (the link pointed already, the page not yet written)
// makes the page all the same and points nothing twice.
func TestSpaceLinksCreateTheFirstSavePointsTheLinkOnce(t *testing.T) {
	t.Parallel()
	for name, racing := range map[string]bool{"first": false, "racing": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			wk, diary := spaceLinksCreateWiki(t)
			if racing {
				wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
					if _, err := wk.Pages.LinkNewOp(ph, access.AsUser("alice"), layouttest.Own("alice", "diary"), "garden"); err != nil {
						t.Fatal(err)
					}
				})
			}
			if w := spaceLinksCreateSave(wk); w.Code != 200 {
				t.Fatalf("save: %d %s", w.Code, w.Body)
			}
			if _, err := wk.Access.PageStore().Stat(context.Background(), layouttest.Own("alice", "garden")); err != nil {
				t.Errorf("the page isn't made: %v", err)
			}
			if text := suiteStoreText(t, wk, diary); text != "# Diary\n\nSee [[spaces/~/alice/garden|Garden]].\n" {
				t.Errorf("diary: %q", text)
			}
		})
	}
}
