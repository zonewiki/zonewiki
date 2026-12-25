package web

import (
	"net/http/httptest"
	"strings"
	"testing"
	"zonewiki/internal/wiki/wikitest"
)

// The Users tab says of a disabled user that the tasks to hand on are the
// main space's, nothing of one whose only task is in another space, and,
// where the main space's task file can't be read, that they couldn't be
// counted: of who can't be given tasks alone.
func TestTheUsersTabSaysWhatTasksToHandOnItCounts(t *testing.T) {
	const counted, unread = "open task in the main space to hand on</a>", "open tasks in the main space couldn't be counted"
	for name, c := range map[string]struct {
		main string
		want map[string][2]bool // user: counted, unread
	}{
		"readable":   {`[{"id": "a", "title": "One", "assignee": "alice"}]`, map[string][2]bool{"alice": {true, false}, "bob": {}, "carol": {}}},
		"unreadable": {"{not tasks", map[string][2]bool{"alice": {false, true}, "bob": {false, true}, "carol": {}}},
	} {
		t.Run(name, func(t *testing.T) {
			sv := removalWiki(t)
			users := sv.wk.Store.Settings().Users
			users["alice"].Disabled, users["bob"].Disabled = true, true
			dev := `[{"id": "b", "title": "Two", "assignee": "bob"}]`
			wikitest.LandTexts(t, sv.wk, "dana", "Tasks", map[string]*string{"main/_tasks/tasks.json": &c.main})
			wikitest.LandTexts(t, sv.wk, "bob", "Tasks", map[string]*string{"~/bob/journal/_tasks/tasks.json": &dev})
			w := httptest.NewRecorder()
			sv.usersPage(w, withUser(httptest.NewRequest("GET", "/admin/users", nil), "dana"))
			for user, want := range c.want {
				_, row, found := strings.Cut(w.Body.String(), `<li data-user="`+user+`"`)
				row, _, _ = strings.Cut(row, "Remove "+user+" from this wiki?")
				if got := [2]bool{strings.Contains(row, counted), strings.Contains(row, unread)}; !found || got != want {
					t.Errorf("%s: row found %v, counted and unread said: %v, want %v: %.600s", user, found, got, want, row)
				}
			}
		})
	}
}
