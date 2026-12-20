package web

import (
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/wiki/wikitest"
)

// The doors that take a typed name keep the key of alice's personal space
// under SpaceStores (place.StoreLayout.Slug): a new page in its folder,
// a rename into it and a note moved into a folder of it land under
// ~/alice/home, not in alice/home.
func TestSpacedSlugDoorsKeepAPrivateSpacesKey(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	note, other := "~/alice/home/2026-01-02_10-00-00_idea", "~/alice/home/2026-01-02_11-00-00_other"
	wk := wikitest.New(t, map[string]string{"main/x": "# X\n", "~/alice/home/a": "# A\n", note: "# Idea\n", other: "# Other\n"})
	wikitest.OnSpaceStores(t, wk, "main", "~/alice/home")
	wk.Store.Cfg.Caps.History = true
	if err := wk.Store.GitSetup(); err != nil {
		t.Fatal(err)
	}
	wikitest.WithGroups(t, wk, nil, "alice")
	d := &twoRootsDoors{t: t, wk: wk, h: web(wk).NewHandler()}
	w := d.do("alice", "POST", "/new", url.Values{"slug": {"My Page"}, "in": {"~/alice/home"}})
	if loc, _ := url.PathUnescape(w.Header().Get("Location")); loc != "/edit/~/alice/home/my-page" {
		t.Errorf("new page in ~/alice/home: %d to %q", w.Code, loc)
	}
	d.do("alice", "POST", "/rename/~/alice/home/a", url.Values{"new_name": {"~/alice/home/Renamed"}})
	d.do("alice", "POST", "/promote/"+note, url.Values{"folder": {"~/alice/home/Notes"}, "name": {"Idea"}})
	// The page view says again what a move to a name there refuses
	// (promote_to, a slug as promotePage sends it), and /new names the
	// folder ?in= gives.
	if body := d.do("alice", "GET", "/page/"+other+"?promote_to="+url.QueryEscape("~/alice/home/renamed"), nil).Body.String(); !strings.Contains(body, `id="page-promote-dialog" class="modal promote-modal" data-title="Other" data-open`) {
		t.Error("the page view doesn't say what a move to ~/alice/home/renamed refuses")
	}
	if body := d.do("alice", "GET", "/new?in="+url.QueryEscape("~/alice/home"), nil).Body.String(); !strings.Contains(body, `value="~/alice/home"`) {
		t.Error("/new?in=~/alice/home doesn't name the folder")
	}
	for _, rel := range []string{"~/alice/home/renamed.md", "~/alice/home/notes/idea.md"} {
		if _, err := os.Stat(filepath.Join(wk.Store.Cfg.Data, filepath.FromSlash(rel))); err != nil {
			t.Errorf("%s: %v", rel, err)
		}
	}
}
