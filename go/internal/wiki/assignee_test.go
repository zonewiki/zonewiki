package wiki_test

import (
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/wiki"
)

// Who a task can be assigned to: a user who isn't disabled, pending or a
// viewer, and isn't called by a reserved name.
func TestAssignable(t *testing.T) {
	t.Parallel()
	s := &wiki.Settings{Users: map[string]*wiki.User{
		"alice": {Name: "alice", Role: people.RoleAdmin}, "bob": {Name: "bob", Role: people.RoleEditor}, "ed": {Name: "ed"},
		"carol": {Name: "carol", Role: people.RoleViewer}, "dan": {Name: "dan", Disabled: true},
		"eve": {Name: "eve", Disabled: true, Pending: true},
	}}
	if got := strings.Join(s.AssignableUsers(), " "); got != "alice bob ed" {
		t.Errorf("AssignableUsers: %q", got)
	}
	for name, why := range map[string]string{"zed": "is not a user", "carol": "is a viewer", "dan": "is disabled",
		"eve": "waiting for an admin"} {
		if s.Assignable(name) || !strings.Contains(s.NotAssignable(name).String(), why) {
			t.Errorf("%s: assignable %v, %q", name, s.Assignable(name), s.NotAssignable(name).String())
		}
	}
	if (&wiki.Settings{}).Assignable("alice") || len((&wiki.Settings{}).AssignableUsers()) != 0 {
		t.Error("without users no one is assignable")
	}
}
