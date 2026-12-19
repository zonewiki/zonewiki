package people

import "testing"

// A change of who is an admin may touch a list (one naming admins),
// though no group changes: MovesAny says so. Settings made by hand, with
// no memo of their people, are worked out as they are.
func TestAChangeOfTheAdminsMovesSomeone(t *testing.T) {
	t.Parallel()
	before := &Settings{Users: map[string]*User{"alice": {Name: "alice", Role: RoleAdmin}, "bob": {Name: "bob", Role: RoleEditor}}}
	after := &Settings{Users: map[string]*User{"alice": {Name: "alice", Role: RoleAdmin}, "bob": {Name: "bob", Role: RoleAdmin}}}
	if NewPeopleChange(before, before).MovesAny(nil) {
		t.Error("no change moves someone")
	}
	if !NewPeopleChange(before, after).MovesAny(nil) {
		t.Error("bob made an admin moves no one")
	}
}
