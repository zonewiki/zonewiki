package web

import (
	"net/http/httptest"
	"strings"
	"testing"

	"zonewiki/internal/asker"
	"zonewiki/internal/people"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// Discuss… is a team's door: not for alice alone, for alice beside bob or
// beside a viewer (who reads and is told).
func TestTeam15bDiscussIsATeams(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, map[string]string{"main/p": "# P\n"})
	sv := web(wk)
	wikitest.WithUsers(t, wk, "alice")
	alice := &shared.Req{User: asker.User("alice")}
	if sv.mayDiscuss(alice, "main/p") {
		t.Error("alice alone is offered Discuss…")
	}
	wk.Store.Settings().Users["carol"] = &wiki.User{Name: "carol", Role: people.RoleViewer}
	if !sv.mayDiscuss(alice, "main/p") {
		t.Error("alice beside a viewer isn't offered Discuss…")
	}
}

// A shared list's page: Follow this list, the Assignee field and the count of
// what no one has are a team's; alice alone has none of them, beside bob
// all three.
func TestTeam15bListPageDoors(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice")
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		wikitest.NewTask(ph, t, wk, "alice", "Sweep", false)
	})
	doors := []string{`id="list-follow"`, `id="task-edit-assignee"`, `class="tasks-unassigned"`}
	alone := team15aGet(t, wk, "alice", "/tasks?list=team").Body.String()
	for _, d := range doors {
		if strings.Contains(alone, d) {
			t.Errorf("alice alone has %s", d)
		}
	}
	wk.Store.Settings().Users["bob"] = &wiki.User{Name: "bob"}
	team := team15aGet(t, wk, "alice", "/tasks?list=team").Body.String()
	for _, d := range doors {
		if !strings.Contains(team, d) {
			t.Errorf("alice beside bob lacks %s", d)
		}
	}
}

// A page's tasks bring who can be assigned for a signed-in name only: a
// visitor, or a Req of no name, is told no one's name.
func TestTeam15bVisitorGetsNoPeople(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice", "bob")
	sv := web(wk)
	for _, who := range []string{store.Visitor, ""} {
		if got := sv.tasksInitial(&shared.Req{User: asker.User(who)}); strings.Contains(got, "alice") {
			t.Errorf("%q is told the names: %s", who, got)
		}
	}
	if got := sv.tasksInitial(sv.newReq(withUser(httptest.NewRequest("GET", "/tasks", nil), "alice"))); !strings.Contains(got, `"bob"`) {
		t.Errorf("alice isn't told who can be assigned: %s", got)
	}
}
