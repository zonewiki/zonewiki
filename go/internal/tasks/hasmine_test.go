package tasks

import (
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/people"
	"zonewiki/internal/tasksyntax"
)

// HasMine asks the role: an editor (accesstest.Users, as the settings file
// gives a user with no role) and an admin have My tasks; a viewer and a
// name the settings don't know have none, and a scope of My tasks shows
// them every task they see (ScopeFilter), not their own alone.
func TestHasMineAsksTheRole(t *testing.T) {
	cn := testTasks(t, nil)
	accesstest.Users(t, cn.Access, "alice", "bob", "carol")
	cn.Settings().Users["bob"].Role = people.RoleAdmin
	cn.Settings().Users["carol"].Role = people.RoleViewer
	for name, want := range map[string]bool{"alice": true, "bob": true, "carol": false, "zed": false} {
		if got := cn.HasMine(access.AsUser(name)); got != want {
			t.Errorf("%s: HasMine %v", name, got)
		}
	}
	// team is left out of My tasks: still every task to a viewer.
	lists := map[string]tasksyntax.ListInfo{"team": {Ref: "team", Name: "team", Params: tasksyntax.ParseTasksParams("home=off")}}
	someone := &access.Task{List: "team", Assignee: "alice"}
	if !cn.ScopeFilter(access.AsUser("carol"), tasksyntax.MineScope, lists)(someone) {
		t.Error("a viewer's My tasks scope isn't every task")
	}
	if cn.ScopeFilter(access.AsUser("bob"), tasksyntax.MineScope, lists)(someone) {
		t.Error("an admin's My tasks holds alice's task")
	}
}
