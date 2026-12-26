package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// moveRowSays: what a move's row says: git's words where each space is a
// store, one's where one store keeps the wiki whole. There the move is one
// version with both sides, a rename to who sees both, and to who sees one
// side told in Zonewiki's words, not the message's (docs/spec/rendering.md).
func moveRowSays(git, one []string) []string {
	if storetest.KeptWhole() {
		return one
	}
	return git
}

// Two pages moved across stores by alice, dev/c to ops/c and ops/d to
// dev/d, at the web's history doors (a page's history at the old name
// and the new, Changes), per reader: alice, who reads dev and ops, reads
// in each row where the page went or came from, linked to the new page
// or the old name's history; carol, who reads ops alone, reads at ops/c that it
// moved in and at ops/d that it moved to another space, and Changes
// tells her no name of dev's; bob, in neither, reads neither page's
// history and no row of the moves. main/e moved to ops: a visitor of the
// public wiki, who reads main alone, reads at main/e that it moved to
// another space, no name of ops's (Changes isn't theirs). Kept whole, on
// SQLite, the rows' words are others (moveRowSays) and link no other side;
// what they must not say to carol, bob and a visitor is the same.
func TestMoveRowAtDoorsNoNameForUnseenSideOnSQLiteToo(t *testing.T) {
	t.Parallel()
	d := linksDoorsWikiToo(t, map[string]string{"dev/c": "# C\n", "ops/d": "# D\n", "main/e": "# E\n"})
	storetest.GitOn(t, d.wk.Store)
	for _, m := range [][3]string{{"dev", "c", "ops"}, {"ops", "d", "dev"}, {"main", "e", "ops"}} {
		if w := linksDoorsMoveConfirmed(d, m[0], m[1], m[2]); w.Code != http.StatusFound {
			t.Fatalf("the move of %s/%s: %d", m[0], m[1], w.Code)
		}
	}
	otherWords := moveRowSays([]string{"Rename"}, []string{"Moved from", "Moved to"}) // the other store's
	for _, c := range []struct {
		user, target string
		code         int
		has, hasn    []string
	}{
		{"alice", "/history/ops/c", 200, moveRowSays([]string{"Moved from “dev/c”", `href="/history/dev/c"`}, []string{"Renamed from “dev/c”"}), otherWords},
		{"alice", "/history/dev/c", 200, moveRowSays([]string{"Moved to “ops/c”", `href="/page/ops/c"`}, []string{"Renamed to “ops/c”"}), otherWords},
		{"alice", "/history/dev/d", 200, moveRowSays([]string{"Moved from “ops/d”", `href="/history/ops/d"`}, []string{"Renamed from “ops/d”"}), otherWords},
		{"alice", "/changes", 200, moveRowSays([]string{"Moved to “ops/c”", "Moved from “dev/c”", "Moved to “dev/d”", "Moved from “ops/d”",
			`href="/page/ops/c"`, `href="/history/dev/c"`, `href="/page/dev/d"`, `href="/history/ops/d"`},
			[]string{"Rename dev/c to ops/c", "Rename ops/d to dev/d"}), otherWords},
		{"carol", "/history/ops/c", 200, []string{"Moved in from another space"}, []string{"dev/"}},
		{"carol", "/history/ops/d", 200, moveRowSays([]string{"Moved to another space"}, []string{"Moved “ops/d” out of this space"}), []string{"dev/"}},
		{"carol", "/changes", 200, moveRowSays([]string{"Move the page ops/c in from another space", "Move the page ops/d to another space"},
			[]string{"Moved in from another space", "Moved “ops/d” out of this space"}), []string{"dev/"}},
		{"bob", "/history/ops/c", 404, nil, nil},
		{"bob", "/history/dev/c", 404, nil, nil},
		{"bob", "/changes", 200, moveRowSays([]string{"Move the page main/e to another space"}, []string{"Moved “main/e” out of this space"}), []string{"dev/", "ops/", "Moved from", "Rename "}},
		{store.Visitor, "/history/main/e", 200, moveRowSays([]string{"Moved to another space"}, []string{"Moved “main/e” out of this space"}), []string{"ops/"}},
		{store.Visitor, "/changes", http.StatusFound, nil, nil}, // Changes is for who signed in
	} {
		var w *httptest.ResponseRecorder
		if c.user == store.Visitor { // not signed in, of a wiki everyone reads
			d.wk.Store.Cfg.Public = store.PublicView
			w = gatesDo(t, d.h, "GET", "localhost", c.target, nil, nil)
			d.wk.Store.Cfg.Public = ""
		} else {
			w = d.do(c.user, "GET", c.target, nil)
		}
		body := w.Body.String()
		if w.Code != c.code {
			t.Errorf("%s's %s: %d, want %d", c.user, c.target, w.Code, c.code)
			continue
		}
		for _, s := range c.has {
			if !strings.Contains(body, s) {
				t.Errorf("%s's %s doesn't say %q", c.user, c.target, s)
			}
		}
		for _, s := range c.hasn {
			if strings.Contains(body, s) {
				i := strings.Index(body, s)
				t.Errorf("%s's %s says %q: %s", c.user, c.target, s, body[max(0, i-300):min(len(body), i+100)])
			}
		}
	}
}

// In sharing mode a row names the other side of a move only where that
// side shows too: alice moved dev/s, tagged noshare, to ops/s, and ops/t
// to dev/t, ops a noshare folder, and renamed dev/r, tagged noshare, to
// dev/q in one store. Sharing her screen she reads at dev/s the one-sided
// words, no name of ops's and no link to it, at dev/t, which came from
// where it wasn't shared, that it was edited, and at dev/r no name of
// dev/q; Changes has none of the three.
func TestMoveRowSharingNoNameOfNoshareSideOnSQLiteToo(t *testing.T) {
	t.Parallel()
	d := linksDoorsWikiToo(t, map[string]string{"dev/s": "---\ntags: [noshare]\n---\n# S\n", "ops/t": "# T\n", "dev/r": "---\ntags: [noshare]\n---\n# R\n"})
	storetest.GitOn(t, d.wk.Store)
	for _, m := range [][3]string{{"dev", "s", "ops"}, {"ops", "t", "dev"}} {
		if w := linksDoorsMoveConfirmed(d, m[0], m[1], m[2]); w.Code != http.StatusFound {
			t.Fatalf("the move of %s/%s: %d", m[0], m[1], w.Code)
		}
	}
	if w := d.do("alice", "POST", "/rename/dev/r", url.Values{"new_name": {"dev/q"}}); w.Code != http.StatusFound || d.text("dev", "q") == "" {
		t.Fatalf("the rename of dev/r: %d %s", w.Code, w.Header().Get("Location"))
	}
	d.wk.Store.Settings().NoshareFolder = []string{"ops/"}
	cookie := gateSession(t, d.wk, "alice").String() + "; " + sharingCookie + "=1"
	for target, has := range map[string][]string{
		"/history/dev/s": moveRowSays([]string{"Moved to another space"}, []string{"Moved “dev/s” out of this space"}),
		"/history/dev/t": {"Edited"},
		"/history/dev/r": nil,
		"/changes":       nil,
	} {
		w := gatesDo(t, d.h, "GET", "localhost", target, http.Header{"Cookie": {cookie}}, nil)
		body := w.Body.String()
		if w.Code != http.StatusOK {
			t.Errorf("alice's %s, sharing: %d", target, w.Code)
			continue
		}
		for _, s := range has {
			if !strings.Contains(body, s) {
				t.Errorf("alice's %s, sharing, doesn't say %q", target, s)
			}
		}
		hidden := []string{"ops/s", "ops/t", "dev/q", "Moved in from", "Move the page dev/"}
		if target == "/changes" {
			hidden = append(hidden, "Moved “dev/")
		}
		for _, s := range hidden {
			if i := strings.Index(body, s); i >= 0 {
				t.Errorf("alice's %s, sharing, says %s: %s", target, s, body[max(0, i-200):min(len(body), i+50)])
			}
		}
	}
}
