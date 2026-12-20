package web

import (
	"net/http"
	"strings"
	"testing"

	"zonewiki/internal/place"
)

// Two pages moved across stores by alice, dev/c to ops/c and ops/d to
// dev/d, at the web's history doors (a page's history at the old name
// and the new, Changes), per reader: alice, who reads dev and ops, reads
// a rename in each; carol, who reads ops alone, reads at ops/c that it
// moved in and at ops/d that it moved to another space, and Changes
// tells her no name of dev's; bob, in neither, reads neither page's
// history and no row of the moves.
func TestMoveRowAtDoorsNoNameForUnseenSide(t *testing.T) {
	d := linksDoorsWiki(t, place.SpaceStores, map[string]string{"dev/c": "# C\n", "ops/d": "# D\n"})
	d.wk.Store.Cfg.Caps.History = true
	if err := d.wk.Store.GitSetup(); err != nil {
		t.Fatal(err)
	}
	for _, m := range [][3]string{{"dev", "c", "ops"}, {"ops", "d", "dev"}} {
		if w := linksDoorsMoveConfirmed(d, m[0], m[1], m[2]); w.Code != http.StatusFound {
			t.Fatalf("the move of %s/%s: %d", m[0], m[1], w.Code)
		}
	}
	for _, c := range []struct {
		user, target string
		code         int
		has, hasn    []string
	}{
		{"alice", "/history/ops/c", 200, []string{"Renamed from “dev/c”"}, nil},
		{"alice", "/history/dev/c", 200, []string{"Renamed to “ops/c”"}, nil},
		{"alice", "/history/dev/d", 200, []string{"Renamed from “ops/d”"}, nil},
		{"alice", "/changes", 200, []string{"Rename dev/c to ops/c", "Rename ops/d to dev/d"}, nil},
		{"carol", "/history/ops/c", 200, []string{"Moved in from another space"}, []string{"dev/"}},
		{"carol", "/history/ops/d", 200, []string{"Moved to another space"}, []string{"dev/"}},
		{"carol", "/changes", 200, []string{"Move the page ops/c in from another space", "Move the page ops/d to another space"}, []string{"dev/"}},
		{"bob", "/history/ops/c", 404, nil, nil},
		{"bob", "/history/dev/c", 404, nil, nil},
		{"bob", "/changes", 200, nil, []string{"dev/", "ops/", "Move the page", "Rename "}},
	} {
		w := d.do(c.user, "GET", c.target, nil)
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
