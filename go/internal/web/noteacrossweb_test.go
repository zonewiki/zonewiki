package web

import (
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"zonewiki/internal/pages"
	"zonewiki/internal/place"
	"zonewiki/internal/wiki/wikitest"
)

// noteAcrossWebPromote: alice's Move to wiki of the note (inner, in her
// personal space) into dev as name, asked, then said yes to as the
// dialog does, linkFrom typed as the page to link it from ("": none);
// the answer to the yes.
func noteAcrossWebPromote(d *linksDoors, inner, name, linkFrom string) *httptest.ResponseRecorder {
	d.t.Helper()
	form := url.Values{"folder": {"dev"}, "name": {name}, "link_from": {linkFrom}}
	at := "/promote/" + d.rel("~alice", inner)
	w := d.do("alice", "POST", at, form)
	m := regexp.MustCompile(`name="confirmed" value="([^"]*)"`).FindStringSubmatch(d.do("alice", "GET", w.Header().Get("Location"), nil).Body.String())
	if w.Code != http.StatusFound || m == nil {
		d.t.Fatalf("the filing asks nothing: %d %q", w.Code, w.Header().Get("Location"))
	}
	form.Set("confirmed", html.UnescapeString(m[1]))
	return d.do("alice", "POST", at, form)
}

// A note filed into dev whose loss in alice's home waits for the next
// start (the aside folder blocked) goes on to the new page saying where
// the old copy is, as a rename does; filing another note out of her home
// then is refused, the dialog saying why in the fixed words.
func TestNoteAcrossWebSaysOldCopyAndWaits(t *testing.T) {
	d := linksDoorsWiki(t, place.SpaceStores, map[string]string{"~alice/2026-01-02_10-00-00_idea": "# Idea\n", "~alice/2026-01-03_10-00-00_plan": "# Plan\n"})
	d.wk.Store.Cfg.Caps.History = true
	if err := d.wk.Store.GitSetup(); err != nil {
		t.Fatal(err)
	}
	aside := d.wk.Store.StatePath("aside")
	wikitest.AfterSequenceGain(d.wk, func() error {
		if err := os.RemoveAll(aside); err != nil {
			return err
		}
		return os.WriteFile(aside, []byte("in the way\n"), 0o600)
	})
	w := noteAcrossWebPromote(d, "2026-01-02_10-00-00_idea", "idea", "")
	where := "/page/" + d.rel("dev", "idea") + "?old_copy=pending&old_at=" + url.QueryEscape(d.rel("~alice", "2026-01-02_10-00-00_idea"))
	if got := w.Header().Get("Location"); w.Code != http.StatusFound || got != where {
		t.Fatalf("the filing with its loss pending: %d %q, want %s", w.Code, got, where)
	}
	w = noteAcrossWebPromote(d, "2026-01-03_10-00-00_plan", "plan", "")
	back := w.Header().Get("Location")
	if w.Code != http.StatusFound || !strings.Contains(back, "refused=pending") {
		t.Fatalf("a filing while a loss waits: %d %q, want back to the dialog, refused=pending", w.Code, back)
	}
	if body := html.UnescapeString(d.do("alice", "GET", back, nil).Body.String()); !strings.Contains(body, pages.ErrMoveWaitsForStart.Error()) {
		t.Errorf("the dialog doesn't say the filing waits: %.300s", body)
	}
}

// A note filed into dev with a page to link it from, changed by hand
// between the two parts, opens that page's editor saying its old copy is
// still in alice's home, as the new page would.
func TestNoteAcrossWebLinkFromSaysOldCopy(t *testing.T) {
	d := linksDoorsWiki(t, place.SpaceStores, map[string]string{"~alice/2026-01-02_10-00-00_idea": "# Idea\n", "~alice/hub": "# Hub\n"})
	d.wk.Store.Cfg.Caps.History = true
	if err := d.wk.Store.GitSetup(); err != nil {
		t.Fatal(err)
	}
	note := d.rel("~alice", "2026-01-02_10-00-00_idea")
	wikitest.AfterSequenceGain(d.wk, func() error {
		return os.WriteFile(filepath.Join(d.wk.Store.Cfg.Data, filepath.FromSlash(note)+".md"), []byte("# Idea by hand\n"), 0o600)
	})
	w := noteAcrossWebPromote(d, "2026-01-02_10-00-00_idea", "idea", d.rel("~alice", "hub"))
	where := w.Header().Get("Location")
	if w.Code != http.StatusFound || !strings.HasPrefix(where, "/edit/"+d.rel("~alice", "hub")+"?paste=") {
		t.Fatalf("the filing with a page to link from: %d %q, want its editor", w.Code, where)
	}
	if body := html.UnescapeString(d.do("alice", "GET", where, nil).Body.String()); !strings.Contains(body, "old copy is still at “"+note+"”") {
		t.Errorf("the editor doesn't say the old copy is left: %.300s", body)
	}
}
