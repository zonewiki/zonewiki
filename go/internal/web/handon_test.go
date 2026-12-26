package web

import (
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/wiki/wikitest"
)

// The Users tab says of a disabled user that the tasks to hand on are the
// main space's, nothing of one whose only task is in another space, and,
// where the main space's task file can't be read, that they couldn't be
// counted: of who can't be given tasks alone.
func TestTheUsersTabSaysWhatTasksToHandOnItCounts(t *testing.T) {
	t.Parallel()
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

// The Remove dialog names the open tasks in the main space the user, still
// active, leaves behind, as no row says them; an admin who isn't in the main
// space, or whom its lost file takes in no more, reads the same of every
// user, whatever tasks there are: that they aren't counted for them.
func TestTheRemoveDialogNamesTheTasksLeftBehind(t *testing.T) {
	t.Parallel()
	const two = `[{"id": "a", "title": "One", "assignee": "alice"}, {"id": "b", "title": "Two", "assignee": "alice"}, {"id": "c", "title": "Three", "assignee": "bob"}]`
	const unseen = "Open tasks in the main space aren't counted, as you aren't in it: some may be assigned to them."
	for name, c := range map[string]struct {
		main    string
		outside string            // why dana, the admin, isn't in the main space: "narrowed", "file gone"; "" she is
		want    map[string]string // user: what the dialog says of tasks
	}{
		"in the main space": {two, "", map[string]string{
			"alice": `<a href="/tasks?view=open&amp;assignee=alice">2 open tasks in the main space</a> are assigned to them and will count as no one's: hand them on first. Tasks in other spaces aren't counted.`,
			"bob":   `<a href="/tasks?view=open&amp;assignee=bob">1 open task in the main space</a> is assigned to them and will count as no one's: hand it on first. Tasks in other spaces aren't counted.`,
			"carol": ""}},
		"unreadable":            {"{not tasks", "", map[string]string{"carol": "Their open tasks in the main space couldn't be counted."}},
		"not in the main space": {two, "narrowed", map[string]string{"alice": unseen, "bob": unseen, "carol": unseen}},
		"nor told it is broken": {"{not tasks", "narrowed", map[string]string{"alice": unseen, "bob": unseen, "carol": unseen}},
		"the space's file gone": {two, "file gone", map[string]string{"alice": unseen, "bob": unseen, "carol": unseen}},
	} {
		t.Run(name, func(t *testing.T) {
			sv := removalWiki(t)
			wikitest.LandTexts(t, sv.wk, "alice", "Tasks", map[string]*string{"main/_tasks/tasks.json": &c.main})
			switch c.outside {
			case "file gone":
				if err := os.Remove(sv.wk.Store.StatePath(people.SpaceFilesDir, place.MainSpaceFile)); err != nil {
					t.Fatal(err)
				}
				sv.wk.Spaces.ReloadSettings()
			case "narrowed":
				if err := sv.wk.Spaces.SpaceMembersOnHost(place.MainSpaceFile, []people.SpaceEntry{{Who: "alice", Role: people.SpaceOwns}}, []string{"everyone", "admins"}); err != nil {
					t.Fatal(err)
				}
			}
			sv.wk.Store.Settings().Users["bob"].Disabled = true
			w := httptest.NewRecorder()
			sv.usersPage(w, withUser(httptest.NewRequest("GET", "/admin/users", nil), "dana"))
			for user, want := range c.want {
				_, row, found := strings.Cut(w.Body.String(), `<li data-user="`+user+`"`)
				row, _, _ = strings.Cut(row, "</li>")
				states, dialog, _ := strings.Cut(row, "Remove "+user+" from this wiki?")
				dialog, _, _ = strings.Cut(dialog, "</p>")
				told := strings.Contains(row, "in the main space")
				if c.outside != "" { // the one sentence, and nothing in the row
					told = strings.Contains(states, "in the main space") || strings.Count(dialog, "in the main space") != 1
				} else if want != "" {
					told = false
				}
				if !found || !strings.Contains(dialog, want) || told {
					t.Errorf("%s: row found %v, the dialog says %q, want %q; the row: %.500s", user, found, dialog, want, states)
				}
			}
		})
	}
}
