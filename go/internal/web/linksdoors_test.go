package web

// A page's links through the doors (design-6b, 6b5): the marks a page
// view gives each reader, the offers of a missing link, and what a rename
// re-points.

import (
	"encoding/json"
	"errors"
	"html"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/branchlocktest"
	"zonewiki/internal/shared"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// linksDoors: a wiki behind its doors (no git unless a test sets it up):
// alice in dev and ops, bob in none, carol in ops; its spaces main, dev,
// ops and alice's own (~alice), each a store.
type linksDoors struct {
	t  *testing.T
	wk *wiki.Wiki
	h  http.Handler
}

// linksDoorsWiki: the wiki with texts, by "key/inner" (key main,
// dev, ops or ~alice), each text expanded (expand); on git alone
// (OnStores skips the test on SQLite).
func linksDoorsWiki(t *testing.T, texts map[string]string) *linksDoors {
	t.Helper()
	return linksDoorsOnStores(t, texts, "main", "dev", "ops", "~/alice/home")
}

// linksDoorsWikiToo: linksDoorsWiki's wiki, for a test that runs on SQLite
// too: the same spaces, readers and pages, there kept whole in one store.
func linksDoorsWikiToo(t *testing.T, texts map[string]string) *linksDoors {
	t.Helper()
	if storetest.KeptWhole() {
		return linksDoorsOnStores(t, texts)
	}
	return linksDoorsWiki(t, texts)
}

// linksDoorsOnStores: linksDoorsWiki's wiki split among the stores split;
// none: its stores are its settings', and the test runs on SQLite too.
func linksDoorsOnStores(t *testing.T, texts map[string]string, split ...string) *linksDoors {
	t.Helper()
	d := &linksDoors{t: t}
	pages := map[string]string{}
	for at, text := range texts {
		key, inner, _ := strings.Cut(at, "/")
		pages[d.rel(key, inner)] = d.expand(text)
	}
	d.wk = wikitest.New(t, pages)
	if len(split) > 0 {
		wikitest.OnStores(t, d.wk, split...)
	}
	wikitest.WithGroups(t, d.wk, nil, "alice:dev,ops", "bob", "carol:ops")
	d.h = web(d.wk).NewHandler()
	return d
}

// rel: the page inner of the space key.
func (d *linksDoors) rel(key, inner string) string {
	if key == "~alice" {
		key = "~/alice/home"
	}
	return key + "/" + inner
}

var linksDoorsRefRE = regexp.MustCompile(`\{(on:)?([^/}]+)/([^}]*)\}`)

// expand: s with each {key/inner} the page's link from the wiki's top
// ("/dev/b"), each {on:key/inner} its rel as a query
// value (dev%2Fb).
func (d *linksDoors) expand(s string) string {
	return linksDoorsRefRE.ReplaceAllStringFunc(s, func(m string) string {
		g := linksDoorsRefRE.FindStringSubmatch(m)
		if rel := d.rel(g[2], g[3]); g[1] == "" {
			return "/" + rel
		} else {
			return url.QueryEscape(rel)
		}
	})
}

// do: one request through the whole handler, with user's session.
func (d *linksDoors) do(user, method, target string, form url.Values) *httptest.ResponseRecorder {
	d.t.Helper()
	return gatesDo(d.t, d.h, method, "localhost", target, http.Header{"Cookie": {gateSession(d.t, d.wk, user).String()}}, form)
}

var linksDoorsLinkRE = regexp.MustCompile(`<(a|span) [^>]*class="wikilink[^"]*"[^>]*>[^<]*</(a|span)>`)

// links: the wikilinks of the page key/inner as user's view shows them.
func (d *linksDoors) links(user, key, inner string) []string {
	d.t.Helper()
	w := d.do(user, "GET", "/page/"+d.rel(key, inner), nil)
	if w.Code != http.StatusOK {
		d.t.Fatalf("%s's view of %s/%s: %d", user, key, inner, w.Code)
	}
	return linksDoorsLinkRE.FindAllString(w.Body.String(), -1)
}

// text: the page's file's text ("" none), read from the wiki's store where
// one keeps it whole.
func (d *linksDoors) text(key, inner string) string {
	if storetest.KeptWhole() {
		text, _, err := d.wk.Access.PageStore().Read(d.t.Context(), d.rel(key, inner))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			d.t.Fatal(err)
		}
		return text
	}
	b, _ := os.ReadFile(filepath.Join(d.wk.Store.Cfg.Data, filepath.FromSlash(d.rel(key, inner))+".md"))
	return string(b)
}

// The marks of a page view per reader: a live link, a missing one with
// the page as ?on=, a link to a page
// not every reader sees marked for who sees it (👥, 🔒) and its label
// alone to who doesn't, whether or not the page is there (a missing dev
// page reads to bob as a hidden one does). A bare link
// is its space's, so dev's [[c]] is dev/c, live; a missing main page
// from dev is marked as shared.
func TestLinksDoorsMarksPerReaderOnSQLiteToo(t *testing.T) {
	t.Parallel()
	texts := map[string]string{
		"main/a": "# A\n\n[[x]] [[gone]] [[{dev/c}|devc]] [[{dev/none}|devnone]] [[{~alice/d}|mine]]\n",
		"main/x": "# X\n", "dev/c": "# C\n", "~alice/d": "# D\n", "ops/o": "# O\n",
		"dev/b": "# B\n\n[[c]] [[nope]] [[{main/x}|mainx]] [[{main/gone2}|maingone]] [[{ops/o}|opso]]\n",
	}
	hidden := func(label string) string { return `<span class="wikilink-hidden">` + label + `</span>` }
	mainA := func(dev ...string) []string {
		return append([]string{`<a href="/page{main/x}" class="wikilink">x</a>`,
			`<a href="/page{main/gone}?on={on:main/a}" class="wikilink wikilink-missing">gone</a>`}, dev...)
	}
	devLinks := []string{
		`<a href="/page{dev/c}" class="wikilink wikilink-group" title="Links to a page of @dev: others see plain text">devc</a>`,
		`<a href="/page{dev/none}" class="wikilink wikilink-missing">devnone</a>`,
		`<a href="/page{~alice/d}" class="wikilink wikilink-private" title="Links to a private page: others see plain text">mine</a>`}
	devB := []string{
		`<a href="/page{dev/c}" class="wikilink">c</a>`,
		`<a href="/page{dev/nope}?on={on:dev/b}" class="wikilink wikilink-missing">nope</a>`}
	d := linksDoorsWikiToo(t, texts)
	want := map[string][]string{
		"alice main/a": mainA(devLinks...),
		"bob main/a":   mainA(hidden("devc"), hidden("devnone"), hidden("mine")),
		"carol main/a": mainA(hidden("devc"), hidden("devnone"), hidden("mine")),
		"alice dev/b": append(devB, `<a href="/page{main/x}" class="wikilink">mainx</a>`,
			`<a href="/page{main/gone2}?from=group:dev" class="wikilink wikilink-missing wikilink-shared-new" title="Creates a shared page">maingone</a>`,
			`<a href="/page{ops/o}" class="wikilink wikilink-group" title="Links to a page of @ops: others see plain text">opso</a>`),
	}
	for who, links := range want {
		user, at, _ := strings.Cut(who, " ")
		key, inner, _ := strings.Cut(at, "/")
		got := d.links(user, key, inner)
		for i := range links {
			links[i] = d.expand(links[i])
		}
		if strings.Join(got, "\n") != strings.Join(links, "\n") {
			t.Errorf("%s's view of %s:\n got %s\nwant %s", user, at, strings.Join(got, "\n     "), strings.Join(links, "\n     "))
		}
	}
}

// A missing link offers a relink (Did you mean) only where RelinkOp would
// point it: a bare one, of the page's own space, carries
// the page as ?on=, its editor offers the page of that name alice sees
// elsewhere, and the relink points the link there. A link from the
// wiki's top into another space ([[/ops/plan]] from dev) carries no
// ?on= (mdtext.TopLink), so its editor offers no relink: pointLinksOp
// leaves such a link be and RelinkOp would refuse.
func TestLinksDoorsRelinkOnlyWhereRelinkOpActs(t *testing.T) {
	t.Parallel()
	d := linksDoorsWiki(t, map[string]string{
		"dev/b": "# B\n\n[[nope]] [[{ops/plan}|plan]]\n", "ops/nope": "# Nope\n", "dev/plan": "# Plan\n",
	})
	links := d.links("alice", "dev", "b")
	if len(links) != 2 || !strings.Contains(links[0], "on="+d.expand("{on:dev/b}")) || strings.Contains(links[1], "on=") ||
		!strings.Contains(links[1], `href="`+d.expand("/page{ops/plan}")+`"`) {
		t.Fatalf("alice's links on dev/b: %q", links)
	}
	follow := func(href string) string {
		href = strings.ReplaceAll(href, "&amp;", "&")
		for i := 0; i < 3; i++ {
			w := d.do("alice", "GET", href, nil)
			if w.Code != http.StatusFound {
				return w.Body.String()
			}
			href = w.Header().Get("Location")
		}
		t.Fatalf("%s redirects on", href)
		return ""
	}
	hrefOf := func(link string) string {
		_, h, _ := strings.Cut(link, `href="`)
		h, _, _ = strings.Cut(h, `"`)
		return h
	}
	if body := follow(hrefOf(links[0])); !strings.Contains(body, `id="same-name-banner"`) || !strings.Contains(body, `value="`+d.rel("ops", "nope")+`"`) {
		t.Errorf("the editor of [[nope]] offers no relink to %s: %.2000s", d.rel("ops", "nope"), body)
	}
	if body := follow(hrefOf(links[1])); strings.Contains(body, `id="same-name-banner"`) {
		t.Errorf("the editor of %s offers a relink: %.2000s", d.rel("ops", "plan"), body)
	}
	missing, _, _ := strings.Cut(strings.TrimPrefix(hrefOf(links[0]), "/page/"), "?")
	w := d.do("alice", "POST", "/relink", url.Values{"on": {d.rel("dev", "b")}, "slug": {missing}, "target": {d.rel("ops", "nope")}})
	want := d.expand("# B\n\n[[{ops/nope}|nope]] [[{ops/plan}|plan]]\n")
	if w.Code != http.StatusSeeOther || d.text("dev", "b") != want {
		t.Errorf("relink: %d, dev/b %q, want %q", w.Code, d.text("dev", "b"), want)
	}
}

// A rename inside dev re-points the links to the page in the places
// whose readers all see dev (FollowsInto: dev itself) and in the
// renamer's own space; in main (bob doesn't see dev) and ops (carol
// doesn't) the links keep the old address. Where a link follows,
// everyone who reads it sees the page, so no words are added (keepWords).
func TestLinksDoorsRenameFollowsWhereAllSee(t *testing.T) {
	t.Parallel()
	link := "[[{dev/c}]] [[c]]\n"
	d := linksDoorsWiki(t, map[string]string{
		"dev/c": "# C\n", "main/a": link, "ops/o": link, "~alice/n": link, "dev/b": link,
	})
	if w := d.do("alice", "POST", "/rename/"+d.rel("dev", "c"), url.Values{"new_name": {d.rel("dev", "c2")}}); w.Code != http.StatusFound {
		t.Fatalf("rename: %d %q", w.Code, w.Header().Get("Location"))
	}
	moved := "[[/dev/c2]] [[c2]]\n" // a bare link of dev's stays bare
	for at, want := range map[string]string{"main/a": d.expand(link), "ops/o": d.expand(link),
		"~alice/n": strings.Replace(moved, "[[c2]]", "[[c]]", 1), "dev/b": moved} {
		key, inner, _ := strings.Cut(at, "/")
		if got := d.text(key, inner); got != want {
			t.Errorf("%s after the rename: %q, want %q", at, got, want)
		}
	}
}

// linksDoorsNotes: the notes as POST /api/render-notes renders them for
// user through the whole handler, each of the task of its id.
func (d *linksDoors) notes(user string, notes, ids []string) []string {
	d.t.Helper()
	body, _ := json.Marshal(map[string][]string{"notes": notes, "note_tasks": ids})
	r := httptest.NewRequest("POST", "/api/render-notes", strings.NewReader(string(body)))
	r.Host = "localhost"
	r.Header.Set("Content-Type", "application/json")
	r.AddCookie(gateSession(d.t, d.wk, user))
	w := httptest.NewRecorder()
	d.h.ServeHTTP(w, r)
	var out struct{ Notes []string }
	if err := json.Unmarshal(w.Body.Bytes(), &out); w.Code != http.StatusOK || err != nil || len(out.Notes) != len(notes) {
		d.t.Fatalf("render-notes as %s: %d %v %.300s", user, w.Code, err, w.Body.String())
	}
	return out.Notes
}

// A task's notes through the doors (renderNotes via apiRenderNotes)
// resolve from the task's owner's space, as the server looks it up from
// the id: a shared task's [[x]] is main's x, alice's private task's [[d]]
// her own d. Bob, who doesn't see her task,
// gets that note from no space: its bare link is its label alone.
func TestLinksDoorsNotesResolveFromTheirTaskOnSQLiteToo(t *testing.T) {
	t.Parallel()
	d := linksDoorsWikiToo(t, map[string]string{"main/x": "# X\n", "~alice/d": "# D\n"})
	var team, mine *access.Task
	d.wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		team = wikitest.NewTask(ph, t, d.wk, "alice", "Sweep", false)
		mine = wikitest.NewTask(ph, t, d.wk, "alice", "Mine", true)
	})
	texts, ids := []string{"[[x]]", "[[d]]"}, []string{team.ID, mine.ID}
	got := d.notes("alice", texts, ids)
	if want := d.expand(`href="/page{main/x}"`); !strings.Contains(got[0], want) {
		t.Errorf("alice's shared note: %s, want %s", got[0], want)
	}
	wantMine := d.expand(`href="/page{~alice/d}"`)
	if !strings.Contains(got[1], wantMine) {
		t.Errorf("alice's own note: %s, want %s", got[1], wantMine)
	}
	bob := d.notes("bob", texts, ids)
	if want := d.expand(`href="/page{main/x}"`); !strings.Contains(bob[0], want) {
		t.Errorf("bob's shared note: %s, want %s", bob[0], want)
	}
	if refused := strings.Contains(bob[1], "wikilink-refused") && !strings.Contains(bob[1], "href"); !refused {
		t.Errorf("alice's note to bob: %s", bob[1])
	}
}

// A page moved to another space through the rename door, its question
// answered as the dialog puts it (6b5 review L2): what the mover's
// readers rule writes (FollowsInto, keepWords). The move lands across stores as a sequence (4e1), each
// store's commit its own paths: the page in ops, gone from dev, the
// link in ops followed, those in main and dev left as written.
func TestLinksDoorsMoveToAnotherSpace(t *testing.T) {
	t.Parallel()
	link := "[[{dev/c}]]\n"
	d := linksDoorsWiki(t, map[string]string{"dev/c": "# C\n", "main/a": link, "ops/o": link, "dev/b": link})
	storetest.GitOn(t, d.wk.Store)
	w := linksDoorsMoveConfirmed(d, "dev", "c", "ops")
	if got, want := w.Header().Get("Location"), "/page/"+d.rel("ops", "c"); w.Code != http.StatusFound || got != want {
		t.Errorf("the confirmed move: %d %q, want %s", w.Code, got, want)
	}
	linksDoorsTexts(d, map[string]string{"main/a": d.expand(link), "ops/o": "[[/ops/c]]\n", "dev/b": d.expand(link), "ops/c": "# C\n", "dev/c": ""})
}

// A move across stores where the stores keep no history (this fixture
// runs no GitSetup: as a wiki without history) is refused in plain words with the move's other checks,
// before its question, nothing written: the rename door sends the name
// back to its dialog, which says the refusal (never a server error).
func TestLinksDoorsMoveAcrossStoresWithoutHistoryRefused(t *testing.T) {
	t.Parallel()
	link := "[[{dev/c}]]\n"
	d := linksDoorsWiki(t, map[string]string{"dev/c": "# C\n", "ops/o": link})
	w := d.do("alice", "POST", "/rename/"+d.rel("dev", "c"), url.Values{"new_name": {d.rel("ops", "c")}})
	where := "/page/" + d.rel("dev", "c") + "?rename_name=" + d.rel("ops", "c")
	if got := w.Header().Get("Location"); w.Code != http.StatusFound || got != where {
		t.Fatalf("the move without history: %d %q %.200s, want %s", w.Code, got, w.Body.String(), where)
	}
	body := html.UnescapeString(d.do("alice", "GET", where, nil).Body.String())
	if !strings.Contains(body, "one of them keeps no history") || strings.Contains(body, `name="confirmed"`) {
		t.Errorf("the dialog doesn't say the refusal, or asks: %.300s", body)
	}
	linksDoorsTexts(d, map[string]string{"ops/o": d.expand(link), "ops/c": "", "dev/c": "# C\n"})
}

// linksDoorsMoveConfirmed: alice's rename of key/inner into the space
// to, asked and its question said yes to as the dialog puts it.
func linksDoorsMoveConfirmed(d *linksDoors, key, inner, to string) *httptest.ResponseRecorder {
	d.t.Helper()
	confirmed := regexp.MustCompile(`name="confirmed" value="([^"]*)"`)
	form := url.Values{"new_name": {d.rel(to, inner)}}
	w := d.do("alice", "POST", "/rename/"+d.rel(key, inner), form)
	m := confirmed.FindStringSubmatch(d.do("alice", "GET", w.Header().Get("Location"), nil).Body.String())
	if w.Code != http.StatusFound || m == nil {
		d.t.Fatalf("the move asks nothing: %d %q", w.Code, w.Header().Get("Location"))
	}
	form.Set("confirmed", html.UnescapeString(m[1]))
	return d.do("alice", "POST", "/rename/"+d.rel(key, inner), form)
}

// linksDoorsTexts: each page "key/inner" of want has its text ("": none).
func linksDoorsTexts(d *linksDoors, want map[string]string) {
	d.t.Helper()
	for at, text := range want {
		key, inner, _ := strings.Cut(at, "/")
		if got := d.text(key, inner); got != text {
			d.t.Errorf("%s after the move: %q, want %q", at, got, text)
		}
	}
}

// Did you mean leaves out a page of the missing link's name in a space
// the asker can't see (6b5 review L4): carol (ops) is
// offered no relink for ops/b's [[nope]] where only dev and alice's
// personal space have a nope; alice, who sees dev, is offered dev's.
func TestLinksDoorsDidYouMeanOnlyWhatTheAskerSeesOnSQLiteToo(t *testing.T) {
	t.Parallel()
	d := linksDoorsWikiToo(t, map[string]string{"ops/b": "# B\n\n[[nope]]\n", "dev/nope": "# Nope\n", "~alice/nope": "# Mine\n"})
	for _, c := range []struct {
		user   string
		offers bool
	}{{"carol", false}, {"alice", true}} {
		links := d.links(c.user, "ops", "b")
		if len(links) != 1 || !strings.Contains(links[0], "on=") {
			t.Fatalf("%s's links on ops/b: %q", c.user, links)
		}
		_, href, _ := strings.Cut(links[0], `href="`)
		href, _, _ = strings.Cut(href, `"`)
		href = strings.ReplaceAll(href, "&amp;", "&")
		var body string
		for i := 0; i < 3; i++ {
			w := d.do(c.user, "GET", href, nil)
			if body = w.Body.String(); w.Code != http.StatusFound {
				break
			}
			href = w.Header().Get("Location")
		}
		banner := strings.Contains(body, `id="same-name-banner"`)
		if banner != c.offers || banner && !strings.Contains(body, `value="`+d.rel("dev", "nope")+`"`) {
			t.Errorf("%s offered a relink %v, want %v: %.1500s", c.user, banner, c.offers, body)
		}
		for _, hidden := range []string{d.rel("~alice", "nope"), d.rel("dev", "nope")} {
			if !c.offers && strings.Contains(body, `value="`+hidden+`"`) {
				t.Errorf("%s is offered %s", c.user, hidden)
			}
		}
	}
}

// A web rename across stores whose loss waits for the next start (the
// aside folder blocked) goes on to the new page saying where the old
// copy is and that the start takes it away, as MCP's answer does; one
// who doesn't see the old place (carol, not in dev) is told without
// its name. The folder view says a kept copy in the same fixed words.
func TestLinksDoorsMoveAcrossStoresSaysOldCopy(t *testing.T) {
	t.Parallel()
	d := linksDoorsWiki(t, map[string]string{"dev/c": "# C\n", "dev/notes/n": "# N\n"})
	storetest.GitOn(t, d.wk.Store)
	aside := d.wk.Store.StatePath("aside")
	wikitest.AfterSequenceGain(d.wk, func() error {
		if err := os.RemoveAll(aside); err != nil {
			return err
		}
		return os.WriteFile(aside, []byte("in the way\n"), 0o600)
	})
	w := linksDoorsMoveConfirmed(d, "dev", "c", "ops")
	where := "/page/" + d.rel("ops", "c") + "?old_copy=pending&old_at=" + url.QueryEscape(d.rel("dev", "c"))
	if got := w.Header().Get("Location"); w.Code != http.StatusFound || got != where {
		t.Fatalf("the move with its loss pending: %d %q, want %s", w.Code, got, where)
	}
	said := map[string]string{
		"alice": "Moved: its old copy at “" + d.rel("dev", "c") + "” is taken away at Zonewiki's next start.",
		"carol": "Moved: its old copy at its old place is taken away at Zonewiki's next start.",
	}
	for who, want := range said {
		if body := html.UnescapeString(d.do(who, "GET", where, nil).Body.String()); !strings.Contains(body, want) {
			t.Errorf("%s isn't told %q: %.300s", who, want, body)
		}
	}
	folder := "/folder/" + d.rel("dev", "notes") + "?old_copy=left&old_at=" + url.QueryEscape(d.rel("ops", "notes"))
	want := "Moved, but its old copy is still at “" + d.rel("ops", "notes") + "”, as it changed meanwhile, or taking it away or a write beside it failed: check it, and remove it there."
	if body := html.UnescapeString(d.do("alice", "GET", folder, nil).Body.String()); !strings.Contains(body, want) {
		t.Errorf("the folder view doesn't say the old copy kept: %.300s", body)
	}
	// Each view with the line names its parameters for js/chrome.js, which
	// takes them out of the address: it holds the old name in plain text.
	for _, at := range []string{where, folder, strings.Replace(where, "/page/", "/edit/", 1)} {
		if body := d.do("alice", "GET", at, nil).Body.String(); !strings.Contains(body, `data-said="old_copy old_at"`) {
			t.Errorf("%s: the line doesn't say which parameters leave the address", at)
		}
	}
	if body := d.do("alice", "GET", "/page/"+d.rel("ops", "c")+"?old_copy=other&old_at=x", nil).Body.String(); strings.Contains(body, "old copy") {
		t.Errorf("an unknown old_copy is said: %.300s", body)
	}
}

// The doors that move a page, a folder or a note between spaces, the new
// copy not committed and the old one waiting for the next start, answer no
// success: a 500 that says both, in the fixed words; also as here with a
// task's link re-pointed, its file among the move's writes.
func TestLinksDoorsUncommittedMoveSaysOldCopyToo(t *testing.T) {
	t.Parallel()
	const idea = "2026-01-02_10-00-00_idea"
	confirmed := regexp.MustCompile(`name="confirmed" value="([^"]*)"`)
	for name, c := range map[string]struct {
		post, at string
		form     func(d *linksDoors) url.Values
	}{
		"a page":        {"/rename/", "dev/c", func(d *linksDoors) url.Values { return url.Values{"new_name": {d.rel("ops", "c")}} }},
		"a folder":      {"/move-folder/", "dev/notes", func(d *linksDoors) url.Values { return url.Values{"space": {d.rel("ops", "")}, "path": {"notes"}} }},
		"a note filed":  {"/promote/", "~alice/" + idea, func(d *linksDoors) url.Values { return url.Values{"folder": {d.rel("ops", "")}, "name": {"idea"}} }},
		"a note append": {"/append/", "~alice/" + idea, func(d *linksDoors) url.Values { return url.Values{"page": {d.rel("ops", "x")}, "heading": {"Idea"}} }},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			d := linksDoorsWiki(t, map[string]string{"dev/c": "# C\n", "dev/notes/n": "# N\n", "ops/x": "# X\n", "~alice/" + idea: "# Idea\n"})
			tasks := filepath.Join(d.wk.Store.Cfg.Data, "ops", "_tasks")
			if err := errors.Join(os.MkdirAll(tasks, 0o777), os.WriteFile(filepath.Join(tasks, "tasks.json"), []byte(`[{"id": "t", "title": "T", "description": "[[/dev/c]] [[/dev/notes/n]] [[/`+
				d.rel("~alice", idea)+`]]", "created_at": "2026-01-02T10:00:00"}]`), 0o666)); err != nil {
				t.Fatal(err)
			}
			storetest.GitOn(t, d.wk.Store)
			key, inner, _ := strings.Cut(c.at, "/")
			form := c.form(d)
			w := d.do("alice", "POST", c.post+d.rel(key, inner), form)
			m := confirmed.FindStringSubmatch(d.do("alice", "GET", w.Header().Get("Location"), nil).Body.String())
			if w.Code != http.StatusFound || m == nil {
				t.Fatalf("the move asks nothing: %d %q", w.Code, w.Header().Get("Location"))
			}
			form.Set("confirmed", html.UnescapeString(m[1]))
			branchlocktest.Lock(t, filepath.Join(d.wk.Store.Cfg.Data, filepath.Dir(filepath.FromSlash(d.rel("ops", "x")))))
			aside := d.wk.Store.StatePath("aside")
			wikitest.AfterSequenceGain(d.wk, func() error { return errors.Join(os.RemoveAll(aside), os.WriteFile(aside, nil, 0o600)) })
			w = d.do("alice", "POST", c.post+d.rel(key, inner), form)
			want := savedInPart + " Moved: its old copy at “" + d.rel(key, inner) + "” is taken away at Zonewiki's next start."
			if got := strings.TrimSpace(w.Body.String()); w.Code != http.StatusInternalServerError || got != want {
				t.Errorf("answers %d %q %q, want 500 %q", w.Code, w.Header().Get("Location"), got, want)
			}
		})
	}
}

// A rename across stores whose record is lost, so that whether the old copy
// is taken away can't be told, says that: on the new page's view, and with the
// new copy not committed in the 500, both; who doesn't see the old place, and
// a shared screen, aren't told its name.
func TestLinksDoorsMoveWhoseRecordIsLostSaysTheOldCopyIsUntold(t *testing.T) {
	t.Parallel()
	for _, locked := range []bool{false, true} {
		d := linksDoorsWiki(t, map[string]string{"dev/c": "# C\n", "ops/x": "# X\n"})
		storetest.GitOn(t, d.wk.Store)
		if locked {
			branchlocktest.Lock(t, filepath.Join(d.wk.Store.Cfg.Data, "ops"))
		}
		wikitest.SequenceNoteLost(t, d.wk, d.rel("ops", "c")+".md")
		w := linksDoorsMoveConfirmed(d, "dev", "c", "ops")
		said := func(at string) string {
			return "Moved: whether its old copy at " + at + " is taken away can't be told: check it after Zonewiki's next start."
		}
		named := said("“" + d.rel("dev", "c") + "”")
		if locked {
			if got := strings.TrimSpace(w.Body.String()); w.Code != http.StatusInternalServerError || got != savedInPart+" "+named {
				t.Errorf("uncommitted: answers %d %q %q, want 500 and both", w.Code, w.Header().Get("Location"), got)
			}
			continue
		}
		where := "/page/" + d.rel("ops", "c") + "?old_copy=unknown&old_at=" + url.QueryEscape(d.rel("dev", "c"))
		if got := w.Header().Get("Location"); w.Code != http.StatusFound || got != where {
			t.Fatalf("the move: %d %q, want %s", w.Code, got, where)
		}
		shown := func(user string, cookie string) string {
			return html.UnescapeString(gatesDo(t, d.h, "GET", "localhost", where, http.Header{"Cookie": {gateSession(t, d.wk, user).String() + cookie}}, nil).Body.String())
		}
		for who, got := range map[string][2]string{
			"alice":                    {shown("alice", ""), named},
			"carol":                    {shown("carol", ""), said("its old place")},
			"alice on a shared screen": {shown("alice", "; "+sharingCookie+"=1"), said("its old place")},
		} {
			if !strings.Contains(got[0], got[1]) {
				t.Errorf("%s isn't told %q: %.300s", who, got[1], got[0])
			}
		}
	}
}

// The wiki's guide, on git and on SQLite: its links to missing pages,
// bare, by a folder and from the wiki's top, are a shared page's: the
// guide is no one's own, so none is marked as going to a shared page, nor
// says it comes from a private one.
func TestLinksDoorsGuidesMissingLinksOnSQLiteToo(t *testing.T) {
	t.Parallel()
	const links = "[[idea]] [[notes/idea]] [[{main/top}|top]] [[{dev/none}|devnone]] [[x]]\n"
	d := linksDoorsOnStores(t, map[string]string{
		"main/wiki-guide": "# Guide\n\n" + links, "main/x": "# X\n", "dev/c": "# C\n",
	})
	if !d.wk.Access.PlaceOf("main/wiki-guide").WikiGuide() {
		t.Fatal("main/wiki-guide isn't the wiki's guide's")
	}
	const missing = `" class="wikilink wikilink-missing">`
	on := "?on=" + d.expand("{on:main/wiki-guide}")
	want := []string{
		`<a href="/page/main/idea` + on + missing + `idea</a>`,
		`<a href="/page/main/notes/idea` + on + missing + `notes/idea</a>`,
		`<a href="/page/main/top` + missing + `top</a>`,
		`<a href="/page/dev/none" class="wikilink wikilink-missing">devnone</a>`,
		`<a href="/page/main/x" class="wikilink">x</a>`,
	}
	if got := d.links("alice", "main", "wiki-guide"); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("alice's view of main/wiki-guide:\n got %s\nwant %s", strings.Join(got, "\n     "), strings.Join(want, "\n     "))
	}
}

// linksDoorsLockGit: git finds the index of the space key locked by one long
// gone, so its commits fail.
func linksDoorsLockGit(d *linksDoors, key string) error {
	lock := filepath.Join(d.wk.Store.Cfg.Data, filepath.FromSlash(key), ".git", "index.lock")
	old := time.Now().Add(-time.Hour)
	return errors.Join(os.WriteFile(lock, nil, 0o644), os.Chtimes(lock, old, old))
}

// A page renamed, moved with its folder, deleted, and a note filed or
// appended, whose commit failed, is said to be saved and not committed: it is
// so on disk. One that couldn't commit first what the page held says that
// nothing was changed, and nothing is.
func TestLinksDoorsMoveNotCommittedIsSaidSo(t *testing.T) {
	t.Parallel()
	const note = "2026-01-02_10-00-00_idea"
	for action, c := range map[string]struct {
		key, from, to string // to: "" gone, nothing in its place
		form          url.Values
	}{
		"/rename/dev/f/b":               {"dev", "f/b", "f/c", url.Values{"new_name": {"dev/f/c"}}},
		"/move-folder/dev/f":            {"dev", "f/b", "g/b", url.Values{"space": {"dev"}, "path": {"g"}}},
		"/delete/dev/f/b":               {"dev", "f/b", "", nil},
		"/promote/~/alice/home/" + note: {"~alice", note, "x/idea", url.Values{"folder": {"~/alice/home/x"}, "name": {"idea"}}},
		"/append/~/alice/home/" + note:  {"~alice", note, "p", url.Values{"page": {"~/alice/home/p"}, "heading": {"Idea"}}},
	} {
		for _, first := range []bool{false, true} {
			d := linksDoorsWiki(t, map[string]string{"dev/f/b": "# B\n\nfern\n", "~alice/" + note: "# Idea\n\nfern\n", "~alice/p": "# P\n"})
			storetest.GitOn(t, d.wk.Store)
			lock, want := func() {
				if err := linksDoorsLockGit(d, d.rel(c.key, "")); err != nil {
					t.Error(err)
				}
			}, savedNotCommitted
			if first { // what a hand left there is to be committed before
				file := filepath.Join(d.wk.Store.Cfg.Data, filepath.FromSlash(d.rel(c.key, c.from))+".md")
				if err := os.WriteFile(file, []byte("# By hand\n\nfern\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				lock()
				want = wiki.MsgNothingChanged.With().String()
			} else {
				wikitest.AtNextCommit(d.wk, lock)
			}
			w := d.do("alice", "POST", action, c.form)
			if w.Code != http.StatusInternalServerError || strings.TrimSpace(w.Body.String()) != want {
				t.Errorf("%s: %d to %q, %.300s; want 500 %s", action, w.Code, w.Header().Get("Location"), w.Body, want)
			}
			if there := d.text(c.key, c.from) != ""; there != first {
				t.Errorf("%s: the old page there: %t", action, there)
			}
			if c.to != "" && strings.Contains(d.text(c.key, c.to), "fern") == first {
				t.Errorf("%s: the new page: %q", action, d.text(c.key, c.to))
			}
		}
	}
	// A new note's script reads the words from JSON.
	d := linksDoorsWiki(t, nil)
	storetest.GitOn(t, d.wk.Store)
	wikitest.AtNextCommit(d.wk, func() {
		if err := linksDoorsLockGit(d, d.rel("~alice", "")); err != nil {
			t.Error(err)
		}
	})
	w := d.do("alice", "POST", "/api/notes", url.Values{"title": {"Fern"}})
	var got map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != http.StatusInternalServerError || got["error"] != savedNotCommitted {
		t.Errorf("a new note: %d %s", w.Code, w.Body)
	}
}

// A link pointed elsewhere on a page whose commit failed is answered so: as
// not committed where the page holds the new link, as not saved whole where
// its file was changed before the commit and may not hold it. Never as
// pointed: the page linked to isn't opened.
func TestLinksDoorsPointedLinkNotCommittedIsSaidSo(t *testing.T) {
	t.Parallel()
	for _, said := range []string{putBackInPart, savedNotCommitted} {
		d := linksDoorsWiki(t, map[string]string{"dev/b": "# B\n\n[[nope]]\n", "ops/nope": "# Nope\n"})
		storetest.GitOn(t, d.wk.Store)
		on := d.rel("dev", "b")
		file := filepath.Join(d.wk.Store.Cfg.Data, filepath.FromSlash(on)+".md")
		wikitest.AtNextCommit(d.wk, func() {
			info, err := os.Lstat(file)
			switch {
			case err != nil:
			case said == savedNotCommitted:
				err = linksDoorsLockGit(d, "dev")
			default: // another text of its size, its times kept
				err = errors.Join(os.WriteFile(file, []byte(strings.Repeat("x", int(info.Size()))), 0o644), os.Chtimes(file, info.ModTime(), info.ModTime()))
			}
			if err != nil {
				t.Error(err)
			}
		})
		w := d.do("alice", "POST", "/relink", url.Values{"on": {on}, "slug": {d.rel("dev", "nope")}, "target": {d.rel("ops", "nope")}})
		if w.Code != http.StatusInternalServerError || strings.TrimSpace(w.Body.String()) != said {
			t.Errorf("%d to %q, %.300s; want 500 %s", w.Code, w.Header().Get("Location"), w.Body, said)
		}
		if strings.Contains(d.text("dev", "b"), "[[nope]]") {
			t.Errorf("the link isn't pointed: %q", d.text("dev", "b"))
		}
	}
}
