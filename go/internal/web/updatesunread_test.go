package web

import (
	"html"
	"net/http"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/shared"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki/wikitest"
)

// Updates past a space that can't be read, dev: alice and ann, an admin,
// both outside it though they still watch a page there, get the page and
// its rows byte for byte as before it broke; bob, who is in it, reads one
// line that some pages couldn't be read, which names no space, and one of
// its guides, in the place of "You're all caught up.".
func TestUpdatesPastAnUnreadSpaceOnSQLiteToo(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, map[string]string{"main/m": "# M\n"})
	wikitest.WithGroups(t, wk, nil, "alice", "bob:dev", "ann")
	wk.Store.Settings().Users["ann"].Role = people.RoleAdmin
	storetest.GitOn(t, wk.Store, "dev")
	a := "# A\n"
	wikitest.LandTexts(t, wk, "bob", "Add dev's page", map[string]*string{"dev/a.md": &a})
	b := "# M\n\nMore\n"
	wikitest.LandTexts(t, wk, "bob", "Update main's page", map[string]*string{"main/m.md": &b})
	for _, who := range []string{"alice", "bob", "ann"} {
		wk.Shared.ChangeWatches(who, func(w *shared.Watched) bool {
			w.Watch = map[string]int64{"main/m": 1, "dev/a": 1}
			return true
		})
	}
	get := func(who, target string) string {
		t.Helper()
		w := team15aGet(t, wk, who, target)
		if w.Code != http.StatusOK {
			t.Fatalf("%s, %s: %d", who, target, w.Code)
		}
		return w.Body.String()
	}
	healthy := map[string]string{}
	each := func(do func(who, target string)) {
		for _, who := range []string{"alice", "ann", "bob"} {
			do(who, "/updates")
			do(who, "/updates?rows=1")
		}
	}
	each(func(who, target string) { healthy[who+target] = get(who, target) })
	wikitest.Unlisted(t, wk, "dev", "dev/a")
	wk.Pages.LastCommits.Lock()
	wk.Pages.LastCommits.Wiki = "" // as after a start
	wk.Pages.LastCommits.Unlock()
	each(func(who, target string) {
		got := get(who, target)
		if line := strings.Contains(html.UnescapeString(got), "Some pages you watch couldn't be read just now."); line != (who == "bob") {
			t.Errorf("%s, %s: the line is there: %v", who, target, line)
		}
		if line := strings.Contains(html.UnescapeString(got), "Whether a guide of dev changed couldn't be read just now."); line != (who == "bob") {
			t.Errorf("%s, %s: the line of dev's guides is there: %v", who, target, line)
		}
		if who != "bob" && got != healthy[who+target] {
			t.Errorf("%s, %s: another answer with dev broken:\n%s\nwant\n%s", who, target, got, healthy[who+target])
		}
		if who == "bob" && target == "/updates" && !strings.Contains(got, `id="updates-clear" hidden`) {
			t.Error("bob is told that he is all caught up")
		}
	})
}
