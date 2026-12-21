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

// Append to page of alice's note to ops' page asks first: the dialog
// comes back open with the move's question, the yes in a hidden field
// and "Yes, append it", nothing written; sent with that yes it appends,
// on to the section on ops' page.
func TestNoteAcrossWebAppendAsksThenLands(t *testing.T) {
	d := linksDoorsWiki(t, place.SpaceStores, map[string]string{"~alice/2026-01-02_10-00-00_idea": "# Idea\n", "ops/x": "# X\n"})
	d.wk.Store.Cfg.Caps.History = true
	if err := d.wk.Store.GitSetup(); err != nil {
		t.Fatal(err)
	}
	note, target := d.rel("~alice", "2026-01-02_10-00-00_idea"), d.rel("ops", "x")
	form := url.Values{"page": {target}, "heading": {"Idea"}}
	w := d.do("alice", "POST", "/append/"+note, form)
	if w.Code != http.StatusFound || !strings.Contains(w.Header().Get("Location"), "append_page=") {
		t.Fatalf("the append without a yes: %d %q, want back to the dialog", w.Code, w.Header().Get("Location"))
	}
	body := d.do("alice", "GET", w.Header().Get("Location"), nil).Body.String()
	m := regexp.MustCompile(`name="confirmed" value="([^"]*)"`).FindStringSubmatch(body)
	if m == nil || !strings.Contains(body, "Yes, append it") || !strings.Contains(html.UnescapeString(body), "New to it") {
		t.Fatalf("the dialog doesn't put the question: %.600s", body)
	}
	if _, err := os.Stat(filepath.Join(d.wk.Store.Cfg.Data, filepath.FromSlash(note)+".md")); err != nil {
		t.Fatalf("the asked append took the note: %v", err)
	}
	form.Set("confirmed", html.UnescapeString(m[1]))
	w = d.do("alice", "POST", "/append/"+note, form)
	if got, want := w.Header().Get("Location"), "/page/"+target+"#idea"; w.Code != http.StatusFound || got != want {
		t.Fatalf("the append with its yes: %d %q, want %s", w.Code, got, want)
	}
	if _, err := os.Stat(filepath.Join(d.wk.Store.Cfg.Data, filepath.FromSlash(note)+".md")); err == nil {
		t.Error("the note is still there")
	}
}

// noteAcrossWebAppendYes: the yes Append to page's dialog puts when
// alice appends the note (inner, in her personal space) to page under
// heading, asked without one: its hidden confirmed field, unescaped.
func noteAcrossWebAppendYes(d *linksDoors, inner, page, heading string) string {
	d.t.Helper()
	w := d.do("alice", "POST", "/append/"+d.rel("~alice", inner), url.Values{"page": {page}, "heading": {heading}})
	m := regexp.MustCompile(`name="confirmed" value="([^"]*)"`).FindStringSubmatch(d.do("alice", "GET", w.Header().Get("Location"), nil).Body.String())
	if w.Code != http.StatusFound || m == nil {
		d.t.Fatalf("the append to %s asks nothing: %d %q", page, w.Code, w.Header().Get("Location"))
	}
	return html.UnescapeString(m[1])
}

// noteAcrossWebAppend: alice's Append to page of the note (inner) to
// page under heading, sent with confirmed as the dialog's hidden field;
// the answer.
func noteAcrossWebAppend(d *linksDoors, inner, page, heading, confirmed string) *httptest.ResponseRecorder {
	d.t.Helper()
	return d.do("alice", "POST", "/append/"+d.rel("~alice", inner), url.Values{"page": {page}, "heading": {heading}, "confirmed": {confirmed}})
}

// noteAcrossWebGit: d's wiki keeping history, as a move across stores
// needs.
func noteAcrossWebGit(t *testing.T, d *linksDoors) {
	t.Helper()
	d.wk.Store.Cfg.Caps.History = true
	if err := d.wk.Store.GitSetup(); err != nil {
		t.Fatal(err)
	}
}

// An append into ops whose loss in alice's home waits for the next start
// (the aside folder blocked) goes on to the section saying where the
// note's old copy is (oldCopyQuery); appending another note of hers
// then, refused only at its landing, brings the dialog back saying why
// in the fixed words.
func TestNoteAcrossWebAppendSaysOldCopyAndWaits(t *testing.T) {
	d := linksDoorsWiki(t, place.SpaceStores, map[string]string{"~alice/2026-01-02_10-00-00_idea": "# Idea\n", "~alice/2026-01-03_10-00-00_plan": "# Plan\n", "ops/x": "# X\n"})
	noteAcrossWebGit(t, d)
	target := d.rel("ops", "x")
	aside := d.wk.Store.StatePath("aside")
	yes := noteAcrossWebAppendYes(d, "2026-01-02_10-00-00_idea", target, "Idea")
	wikitest.AfterSequenceGain(d.wk, func() error {
		if err := os.RemoveAll(aside); err != nil {
			return err
		}
		return os.WriteFile(aside, []byte("in the way\n"), 0o600)
	})
	w := noteAcrossWebAppend(d, "2026-01-02_10-00-00_idea", target, "Idea", yes)
	where := "/page/" + target + "?old_copy=pending&old_at=" + url.QueryEscape(d.rel("~alice", "2026-01-02_10-00-00_idea")) + "#idea"
	if got := w.Header().Get("Location"); w.Code != http.StatusFound || got != where {
		t.Fatalf("the append with its loss pending: %d %q, want %s", w.Code, got, where)
	}
	w = noteAcrossWebAppend(d, "2026-01-03_10-00-00_plan", target, "Plan", noteAcrossWebAppendYes(d, "2026-01-03_10-00-00_plan", target, "Plan"))
	back := w.Header().Get("Location")
	if w.Code != http.StatusFound || !strings.Contains(back, "append_page=") || !strings.Contains(back, "refused=pending") {
		t.Fatalf("an append while a loss waits: %d %q, want back to the dialog, refused=pending", w.Code, back)
	}
	if body := html.UnescapeString(d.do("alice", "GET", back, nil).Body.String()); !strings.Contains(body, pages.ErrMoveWaitsForStart.Error()) {
		t.Errorf("the dialog doesn't say the append waits: %.300s", body)
	}
}

// The yes the dialog put for an append to ops/x, sent with ops/y, is no
// yes to that append: the dialog comes back asking of ops/y, nothing
// written.
func TestNoteAcrossWebAppendYesForAnotherPageAsksAgain(t *testing.T) {
	d := linksDoorsWiki(t, place.SpaceStores, map[string]string{"~alice/2026-01-02_10-00-00_idea": "# Idea\n", "ops/x": "# X\n", "ops/y": "# Y\n"})
	noteAcrossWebGit(t, d)
	note, other := d.rel("~alice", "2026-01-02_10-00-00_idea"), d.rel("ops", "y")
	yes := noteAcrossWebAppendYes(d, "2026-01-02_10-00-00_idea", d.rel("ops", "x"), "Idea")
	w := noteAcrossWebAppend(d, "2026-01-02_10-00-00_idea", other, "Idea", yes)
	back := w.Header().Get("Location")
	if w.Code != http.StatusFound || !strings.Contains(back, "append_page="+url.QueryEscape(other)) {
		t.Fatalf("ops/x's yes sent with ops/y: %d %q, want back to the dialog", w.Code, back)
	}
	if body := d.do("alice", "GET", back, nil).Body.String(); !strings.Contains(body, `name="confirmed"`) {
		t.Errorf("the dialog doesn't ask again: %.600s", body)
	}
	if _, err := os.Stat(filepath.Join(d.wk.Store.Cfg.Data, filepath.FromSlash(note)+".md")); err != nil {
		t.Errorf("the append asked again took the note: %v", err)
	}
	if got, _ := os.ReadFile(filepath.Join(d.wk.Store.Cfg.Data, filepath.FromSlash(other)+".md")); string(got) != "# Y\n" {
		t.Errorf("ops/y holds %q", got)
	}
}

// Append to page of a note linking into alice's home, to ops' page, puts
// the links it writes plain in the dialog's question, as text (a tag in
// a link's words shows as written); the yes writes them as their words.
func TestNoteAcrossWebAppendListsPlainLinks(t *testing.T) {
	d := linksDoorsWiki(t, place.SpaceStores, map[string]string{"~alice/2026-01-02_10-00-00_idea": "# Idea\n\n[[plan|<i>p</i>]]\n", "ops/x": "# X\n"})
	d.wk.Store.Cfg.Caps.History = true
	if err := d.wk.Store.GitSetup(); err != nil {
		t.Fatal(err)
	}
	note, target := d.rel("~alice", "2026-01-02_10-00-00_idea"), d.rel("ops", "x")
	form := url.Values{"page": {target}, "heading": {"Idea"}}
	w := d.do("alice", "POST", "/append/"+note, form)
	body := d.do("alice", "GET", w.Header().Get("Location"), nil).Body.String()
	m := regexp.MustCompile(`name="confirmed" value="([^"]*)"`).FindStringSubmatch(body)
	if m == nil || !strings.Contains(body, "become plain text or lead to no page: [[plan|&lt;i&gt;p&lt;/i&gt;]].") || strings.Contains(body, "<i>p</i>") {
		t.Fatalf("the dialog doesn't list the link as text: %.900s", body)
	}
	form.Set("confirmed", html.UnescapeString(m[1]))
	if w = d.do("alice", "POST", "/append/"+note, form); w.Code != http.StatusFound || !strings.HasPrefix(w.Header().Get("Location"), "/page/"+target) {
		t.Fatalf("the append with its yes: %d %q", w.Code, w.Header().Get("Location"))
	}
	got, err := os.ReadFile(filepath.Join(d.wk.Store.Cfg.Data, filepath.FromSlash(target)+".md"))
	if err != nil || !strings.Contains(string(got), "## Idea") || strings.Contains(string(got), "[[") {
		t.Errorf("ops/x reads %q, %v", got, err)
	}
}
