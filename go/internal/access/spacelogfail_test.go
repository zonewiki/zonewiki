package access

import (
	"os"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/plaintest"
)

// A change of a space's members or title whose line .zone/spaces.log can't
// take is made all the same, and its error output has the line
// (RecordSpaceChange).
func TestALineTheSpaceLogCantTakeGoesToTheErrorOutput(t *testing.T) { // no t.Parallel: StderrOf
	members := func(who ...string) func(*Access) error {
		return func(ac *Access) error {
			entries := []people.SpaceEntry{{Who: "alice", Role: people.SpaceOwns}}
			for _, w := range who {
				entries = append(entries, people.SpaceEntry{Who: w, Role: people.SpaceWrites})
			}
			return ac.SetSpaceMembers("alice", "garden", entries)
		}
	}
	sees := func(ac *Access, name string) bool { return ac.Sees(SpacePlace("garden"), AsUser(name)) }
	for name, c := range map[string]struct {
		change func(*Access) error
		made   func(*Access) bool
		line   string // of the log line, what the error output says
	}{
		"letting in": {members("bob", "frank"),
			func(ac *Access) bool { return sees(ac, "frank") },
			`"by":"alice","space":"garden","added":["frank:writes"]`},
		"taking out": {members(),
			func(ac *Access) bool { return !sees(ac, "bob") },
			`"by":"alice","space":"garden","removed":["bob"]`},
		"title": {func(ac *Access) error { return ac.SetSpaceTitle("alice", "garden", "Beds", nil) },
			func(ac *Access) bool { sp, _ := ac.Space("garden"); return sp.Title == "Beds" },
			`"by":"alice","space":"garden","title":"Beds"`},
	} {
		t.Run(name, func(t *testing.T) {
			ac := opsAccess(t)
			path := ac.StatePath(people.SpacesLogName)
			if err := os.RemoveAll(path); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(path, 0o700); err != nil { // no file can be opened there, by root neither
				t.Fatal(err)
			}
			var err error
			said := plaintest.StderrOf(t, func() { err = c.change(ac) })
			if err != nil {
				t.Errorf("answered as failed: %v", err)
			}
			if !c.made(ac) {
				t.Error("the change isn't in effect")
			}
			if !strings.Contains(said, people.SpacesLogName+" can't be written") || !strings.Contains(said, c.line) {
				t.Errorf("the error output says %q, want the line with %s", said, c.line)
			}
		})
	}
}
