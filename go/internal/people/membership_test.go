package people

import (
	"fmt"
	"testing"

	"zonewiki/internal/place"
)

// A made space's everyone takes in no one who isn't a user of the wiki:
// not the visitor, no one without a name, no stranger.
func TestAMadeSpacesEveryoneIsTheUsers(t *testing.T) {
	s := &Settings{Users: map[string]*User{"bob": {Name: "bob"}}}
	e := MemberEntry{everyUser, "", SpaceWrites}
	for _, who := range []string{"_visitor", "", "stranger"} {
		if e.takesIn(s, who) {
			t.Errorf("a made space's everyone takes in %q", who)
		}
	}
	if !e.takesIn(s, "bob") {
		t.Error("a made space's everyone leaves out bob, a user")
	}
}

// An entry of no kind takes in no one, nor does a group's, whose people
// RoleIn looks up: not even a user of that name.
func TestAnEntryOfNoKindTakesInNoOne(t *testing.T) {
	s := &Settings{Users: map[string]*User{"bob": {Name: "bob"}}}
	for _, e := range []MemberEntry{{}, {noEntry, "bob", SpaceOwns}, {aGroup, "bob", SpaceOwns}} {
		for _, who := range []string{"bob", ""} {
			if e.takesIn(s, who) {
				t.Errorf("%+v takes in %q", e, who)
			}
		}
	}
}

// What is asked about places the settings don't know isn't kept, so what
// is kept can't grow with the names asked about.
func TestPeopleAreKeptForKnownPlacesAlone(t *testing.T) {
	s := &Settings{Users: map[string]*User{"zed": {Name: "zed"}}}
	f := newSettingsPeople(s)
	for i := range 50 {
		_ = f.Place(place.Place{Kind: place.OfSpace, Name: fmt.Sprintf("nosuch%d", i)}, MemberList{})
		_ = f.Place(place.Place{Kind: place.OfUser, Name: fmt.Sprintf("nobody%d", i)}, MemberList{})
	}
	_ = f.Place(place.Place{Kind: place.OfUser, Name: "zed"}, MemberList{})
	f.mu.Lock()
	defer f.mu.Unlock()
	for p := range f.places {
		if !f.Kept(p) {
			t.Errorf("kept the people of %v, a place the settings don't know", p)
		}
	}
	if len(f.places) != 1 {
		t.Errorf("kept %d places, want zed's alone: %v", len(f.places), f.places)
	}
}
